//go:build !js && !wasip1

package main

import (
	"archive/tar"
	"compress/bzip2"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Android has no ffmpeg on the device and no way to run one that is not shipped
// with the app, so goi builds one with the NDK and puts it in the APK as a
// native library. Android 10 blocks executing a file from the app's own data
// directory; the extracted lib directory is the one place exec is allowed, and
// the activity hands its path to Go.
const (
	androidFFmpegVersion = "7.1"
	// androidFFmpegRev names the build's flag set, so changing what is compiled
	// in rebuilds the cache instead of silently reusing the old binary.
	androidFFmpegRev = "r3"
	androidFFmpegURL = "https://ffmpeg.org/releases/ffmpeg-" + androidFFmpegVersion + ".tar.bz2"
	// androidFFmpegSHA is the release tarball's checksum, so a download that
	// changed under us is refused instead of built.
	androidFFmpegSHA = "fd59e6160476095082e94150ada5a6032d7dcc282fe38ce682a00c18e7820528"

	// ffmpeg's https needs a TLS backend, and Android has none to link against,
	// so a static OpenSSL is built first and linked into the player.
	androidOpenSSLVersion = "3.5.1"
	androidOpenSSLURL     = "https://github.com/openssl/openssl/releases/download/openssl-" + androidOpenSSLVersion + "/openssl-" + androidOpenSSLVersion + ".tar.gz"
	androidOpenSSLSHA     = "529043b15cffa5f36077a4d0af83f3de399807181d607441d734196d889b641f"
)

// androidFFmpegCache is where the built binary waits between apps.
func androidFFmpegCache() string {
	return filepath.Join(homeDir(), "android-deps", "ffmpeg-android")
}

// androidFFmpegBinary is the cached binary for an ABI, or the one
// GOI_FFMPEG_ANDROID names. The override is the app's own business: a binary
// that does not match the device fails when the player runs it.
func androidFFmpegBinary(target androidTarget) (string, bool) {
	if p := os.Getenv("GOI_FFMPEG_ANDROID"); p != "" {
		return p, isFile(p)
	}
	p, _ := androidFFmpegBinaryPath(target)
	return p, isFile(p)
}

// ensureAndroidFFmpeg returns the ffmpeg built for the phone, building it from
// source the first time. The build needs make, the NDK's clang, and network for
// the one tarball; after that the binary is reused by every app.
func ensureAndroidFFmpeg(tools androidTools, target androidTarget, stdout io.Writer) (string, error) {
	if p, ok := androidFFmpegBinary(target); ok {
		return p, nil
	}
	ssl, err := ensureAndroidOpenSSL(tools, target, stdout)
	if err != nil {
		return "", err
	}
	if p := os.Getenv("GOI_FFMPEG_ANDROID"); p != "" {
		return "", fmt.Errorf("GOI_FFMPEG_ANDROID: %s is not a file", p)
	}
	if _, err := exec.LookPath("make"); err != nil {
		return "", fmt.Errorf("building ffmpeg for Android needs make on PATH: %w", err)
	}
	cache := androidFFmpegCache()
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", err
	}
	fmt.Fprintf(stdout, "goi: building ffmpeg for Android %s (the first build for an ABI does this once, a few minutes)\n", target.ABI)

	work, err := os.MkdirTemp(cache, "build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	tarball := filepath.Join(work, "ffmpeg.tar.bz2")
	fmt.Fprintln(stdout, "goi: downloading", androidFFmpegURL)
	if err := downloadFile(androidFFmpegURL, tarball, androidFFmpegSHA); err != nil {
		return "", fmt.Errorf("ffmpeg source: %w", err)
	}
	src := filepath.Join(work, "src")
	if err := extractTarBz2(tarball, src); err != nil {
		return "", err
	}
	os.Remove(tarball)
	root := filepath.Join(src, "ffmpeg-"+androidFFmpegVersion)
	if !isDir(root) {
		return "", fmt.Errorf("the ffmpeg archive has no ffmpeg-%s directory", androidFFmpegVersion)
	}

	if err := configureAndroidFFmpeg(root, tools, ssl, target); err != nil {
		return "", err
	}
	// make writes thousands of lines; on a failure the last ones are the reason.
	logFile := filepath.Join(work, "make.log")
	log, err := os.Create(logFile)
	if err != nil {
		return "", err
	}
	cmd := exec.Command("make", fmt.Sprintf("-j%d", runtime.NumCPU()))
	cmd.Dir = root
	cmd.Stdout, cmd.Stderr = log, log
	buildErr := cmd.Run()
	log.Close()
	if buildErr != nil {
		return "", fmt.Errorf("make ffmpeg: %w\n%s", buildErr, tailFile(logFile, 20))
	}
	built := filepath.Join(root, "ffmpeg")
	if !isFile(built) {
		return "", fmt.Errorf("ffmpeg built no binary in %s", root)
	}
	dst, _ := androidFFmpegBinaryPath(target)
	if err := copyFile(built, dst, 0o755); err != nil {
		return "", err
	}
	// The binary is LGPL; an app that ships it ships the licence too.
	if lic := filepath.Join(root, "COPYING.LGPLv2.1"); isFile(lic) {
		_ = copyFile(lic, filepath.Join(cache, "COPYING.LGPLv2.1"), 0o644)
	}
	return dst, nil
}

// androidFFmpegBinaryPath is the cached path for an ABI, ignoring
// GOI_FFMPEG_ANDROID.
func androidFFmpegBinaryPath(target androidTarget) (string, error) {
	cache := androidFFmpegCache()
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", err
	}
	return filepath.Join(cache,
		"ffmpeg-"+androidFFmpegVersion+"-"+androidFFmpegRev+"-"+target.ABI), nil
}

// androidOpenSSLPath is where the cross-built OpenSSL for an ABI lives.
func androidOpenSSLPath(target androidTarget) string {
	return filepath.Join(homeDir(), "android-deps", "openssl-android",
		"openssl-"+androidOpenSSLVersion+"-"+target.ABI)
}

// ensureAndroidOpenSSL builds a static OpenSSL for the phone, which is what
// ffmpeg's https protocol links against. It is the one dependency that has to
// be built before the player, and only once.
func ensureAndroidOpenSSL(tools androidTools, target androidTarget, stdout io.Writer) (string, error) {
	prefix := androidOpenSSLPath(target)
	if isFile(filepath.Join(prefix, "lib", "libssl.a")) {
		return prefix, nil
	}
	if err := os.MkdirAll(filepath.Dir(prefix), 0o755); err != nil {
		return "", err
	}
	fmt.Fprintf(stdout, "goi: building openssl for Android %s (https in the player; once)\n", target.ABI)
	work, err := os.MkdirTemp(filepath.Dir(prefix), "build-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)

	archive := filepath.Join(work, "openssl.tar.gz")
	fmt.Fprintln(stdout, "goi: downloading", androidOpenSSLURL)
	if err := downloadFile(androidOpenSSLURL, archive, androidOpenSSLSHA); err != nil {
		return "", fmt.Errorf("openssl source: %w", err)
	}
	src := filepath.Join(work, "src")
	if err := extractTarGz(archive, src); err != nil {
		return "", err
	}
	os.Remove(archive)
	root := filepath.Join(src, "openssl-"+androidOpenSSLVersion)
	if !isDir(root) {
		return "", fmt.Errorf("the openssl archive has no openssl-%s directory", androidOpenSSLVersion)
	}

	tc := filepath.Join(tools.ndk, "toolchains", "llvm", "prebuilt", hostTag(), "bin")
	cmd := exec.Command("./Configure", target.OpenSSL,
		fmt.Sprintf("-D__ANDROID_API__=%d", androidMinAPI),
		"no-shared", "no-tests", "no-apps", "no-docs", "--prefix="+prefix)
	cmd.Dir = root
	env := envWith(os.Environ(), "PATH", tc+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd.Env = envWith(env, "ANDROID_NDK_ROOT", tools.ndk)
	if err := runToLog(cmd, filepath.Join(work, "openssl-build.log")); err != nil {
		return "", err
	}
	for _, args := range [][]string{
		{"-j" + fmt.Sprint(runtime.NumCPU())},
		{"install_sw"},
	} {
		cmd := exec.Command("make", args...)
		cmd.Dir = root
		cmd.Env = env
		if err := runToLog(cmd, filepath.Join(work, "openssl-build.log")); err != nil {
			return "", err
		}
	}
	if !isFile(filepath.Join(prefix, "lib", "libssl.a")) {
		return "", fmt.Errorf("openssl built no libssl.a in %s", prefix)
	}
	return prefix, nil
}

// runToLog runs one build step, appending its output to a log file, and turns a
// failure into the log's last lines.
func runToLog(cmd *exec.Cmd, logPath string) error {
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w\n%s", strings.Join(cmd.Args, " "), err, tailFile(logPath, 20))
	}
	return nil
}

// configureAndroidFFmpeg runs ffmpeg's configure for Android. Only what the
// player asks for is kept — demuxers, decoders, the rawvideo and s16le outputs,
// http and file protocols — so the binary stays around 14 MB instead of 60.
func configureAndroidFFmpeg(root string, tools androidTools, ssl string, target androidTarget) error {
	tc := filepath.Join(tools.ndk, "toolchains", "llvm", "prebuilt", hostTag(), "bin")
	cc := filepath.Join(tc, fmt.Sprintf("%s%d-clang", target.Triple, androidMinAPI))
	args := []string{
		"--target-os=android",
		"--arch=" + target.FFArch,
		"--cpu=" + target.FFCPU,
		"--enable-cross-compile",
		"--cc=" + cc,
		"--cxx=" + cc + "++",
		"--ar=" + filepath.Join(tc, "llvm-ar"),
		"--ranlib=" + filepath.Join(tc, "llvm-ranlib"),
		"--strip=" + filepath.Join(tc, "llvm-strip"),
		"--nm=" + filepath.Join(tc, "llvm-nm"),
		"--sysroot=" + filepath.Join(tc, "..", "sysroot"),
		"--disable-shared",
		"--enable-static",
		"--disable-doc",
		"--disable-ffplay",
		"--disable-ffprobe",
		"--disable-avdevice",
		"--disable-encoders",
		// The rawvideo and s16le outputs the player reads are encoders too, and
		// the null muxer needs wrapped_avframe.
		"--enable-encoder=rawvideo,pcm_s16le,wrapped_avframe",
		"--disable-muxers",
		"--enable-muxer=rawvideo,s16le,null",
		"--disable-filters",
		"--enable-filter=scale,fps,format,aresample,aformat,setpts,asetpts,atrim,trim,null,copy,anull",
		"--disable-indevs",
		"--disable-outdevs",
		"--enable-openssl",
		"--extra-cflags=-I" + filepath.Join(ssl, "include"),
		"--extra-ldflags=-L" + filepath.Join(ssl, "lib"),
		"--extra-libs=-ldl",
	}
	if target.FFArch == "x86_64" {
		// ffmpeg's x86 assembly needs nasm, which a desktop build machine does
		// not always have; the C paths decode an emulator's video size fine.
		args = append(args, "--disable-asm")
	}
	cmd := exec.Command("./configure", args...)
	cmd.Dir = root
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("configure ffmpeg: %w\n%s", err, tailText(out.String(), 20))
	}
	return nil
}

// extractTarBz2 unpacks a source archive, refusing entries that would land
// outside dst.
func extractTarBz2(archive, dst string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	return extractTar(bzip2.NewReader(f), dst)
}

// extractTarGz is extractTarBz2 for the openssl tarball.
func extractTarGz(archive, dst string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zr.Close()
	return extractTar(zr, dst)
}

// extractTar unpacks an archive, refusing entries that would land outside dst.
func extractTar(r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(header.Name)
		if name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) || filepath.IsAbs(name) {
			return fmt.Errorf("the archive has an unsafe path: %s", header.Name)
		}
		target := filepath.Join(dst, name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(header.Mode))
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
}

// tailFile returns the last n lines of a file, for an error message.
func tailFile(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return tailText(string(b), n)
}

func tailText(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// installAndroidFFmpeg puts the phone's ffmpeg in the APK's lib directory and
// the licence next to it. The activity tells Go the extracted directory, so the
// player runs this binary like it runs the desktop's.
func installAndroidFFmpeg(dir string, tools androidTools, target androidTarget, stdout io.Writer) error {
	bin, err := ensureAndroidFFmpeg(tools, target, stdout)
	if err != nil {
		return err
	}
	dst := filepath.Join(dir, "android", "app", "src", "main", "jniLibs", target.ABI, "libffmpeg.so")
	if info, err := os.Stat(dst); err != nil || !sameSize(info, bin) {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := copyFile(bin, dst, 0o755); err != nil {
			return err
		}
	}
	license := filepath.Join(androidFFmpegCache(), "COPYING.LGPLv2.1")
	if isFile(license) {
		assets := filepath.Join(dir, "android", "app", "src", "main", "assets", "ffmpeg")
		if err := os.MkdirAll(assets, 0o755); err != nil {
			return err
		}
		_ = copyFile(license, filepath.Join(assets, "COPYING.LGPLv2.1"), 0o644)
	}
	return nil
}

// sameSize reports whether an existing libffmpeg.so has the size of the cached
// binary, so a rebuild does not copy 14 MB on every run.
func sameSize(info os.FileInfo, bin string) bool {
	other, err := os.Stat(bin)
	return err == nil && info.Size() == other.Size() && info.Mode().IsRegular()
}
