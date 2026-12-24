package ui

import "strings"

// androidMime is the MIME type a SAF picker filters by: Android has no glob
// patterns, so the first pattern goi knows is turned into its type and anything
// unknown shows every file.
func androidMime(filters []FileFilter) string {
	for _, f := range filters {
		for _, pattern := range f.Patterns {
			if m, ok := mimeForPattern(pattern); ok {
				return m
			}
		}
	}
	return "*/*"
}

// mimeForPattern maps the pattern a design or a FileFilter writes to the MIME
// type Android filters by.
func mimeForPattern(pattern string) (string, bool) {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	pattern = strings.TrimPrefix(pattern, "*")
	pattern = strings.TrimPrefix(pattern, ".")
	ext, _, _ := strings.Cut(pattern, ";")
	switch ext {
	case "png":
		return "image/png", true
	case "jpg", "jpeg":
		return "image/jpeg", true
	case "gif":
		return "image/gif", true
	case "webp":
		return "image/webp", true
	case "svg":
		return "image/svg+xml", true
	case "pdf":
		return "application/pdf", true
	case "json":
		return "application/json", true
	case "html", "htm":
		return "text/html", true
	case "css":
		return "text/css", true
	case "js", "mjs":
		return "text/javascript", true
	case "txt", "md", "log", "goi":
		return "text/plain", true
	case "csv":
		return "text/csv", true
	case "mp4", "m4v", "mov":
		return "video/*", true
	case "mp3", "wav", "ogg", "m4a", "flac":
		return "audio/*", true
	case "zip":
		return "application/zip", true
	}
	return "", false
}
