//go:build !nogpu

package render

import (
	"context"
	"errors"
	"fmt"
	"image"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
	"github.com/goi-gui/goi/internal/paint"
	"github.com/goi-gui/goi/internal/text"
)

// NewHeadless creates a GPU renderer with no window surface, for offscreen
// screenshot tests. It requests an adapter without a compatible surface; on a
// machine with a Vulkan/Metal/D3D12 software or hardware adapter it works the
// same as the window renderer. Call Release when done.
func NewHeadless() (*GPU, error) {
	return NewHeadlessWith(nil)
}

// NewHeadlessWith is NewHeadless with a hook to configure the text library
// before the first pipeline is built, such as registering an app's fonts.
func NewHeadlessWith(setup func(*text.Library) error) (*GPU, error) {
	inst, err := wgpu.CreateInstance(nil)
	if err != nil {
		return nil, fmt.Errorf("render: headless instance: %w", err)
	}
	g := &GPU{
		instance: inst,
		scale:    1,
		vsync:    true,
		capacity: 256,
		samples:  DefaultSamples,
	}
	adapter, err := inst.RequestAdapter(&wgpu.RequestAdapterOptions{})
	if err != nil {
		g.Release()
		return nil, fmt.Errorf("render: headless adapter: %w", err)
	}
	g.adapter = adapter
	device, err := adapter.RequestDevice(nil)
	if err != nil {
		g.Release()
		return nil, fmt.Errorf("render: headless device: %w", err)
	}
	g.device = device
	g.queue = device.Queue()
	g.format = gputypes.TextureFormatRGBA8Unorm
	g.hdrCaps = HDRCapabilities{Backend: "headless", Reason: "headless renderer has no presentation surface; SDR RGBA8 only"}
	g.textLib = text.NewLibrary()
	if setup != nil {
		if err := setup(g.textLib); err != nil {
			g.Release()
			return nil, err
		}
	}
	if err := g.initText(g.textLib); err != nil {
		g.Release()
		return nil, err
	}
	if err := g.initImages(); err != nil {
		g.Release()
		return nil, err
	}
	if err := g.initPipeline(); err != nil {
		g.Release()
		return nil, err
	}
	return g, nil
}

// RenderOffscreen draws list into an offscreen RGBA image of width x height
// device pixels at the given logical scale. The frame follows the same
// pipelines and shaders as the window renderer.
func (g *GPU) RenderOffscreen(list *paint.List, width, height int, scale float32) (*image.RGBA, error) {
	if g == nil || g.closed {
		return nil, errors.New("render: headless renderer is closed")
	}
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("render: offscreen size must be positive, got %dx%d", width, height)
	}
	if scale <= 0 {
		scale = 1
	}
	g.headlessImage = nil
	if err := g.Resize(width, height, scale); err != nil {
		return nil, err
	}
	if err := g.Render(list, width, height); err != nil {
		return nil, err
	}
	img := g.headlessImage
	g.headlessImage = nil
	if img == nil {
		return nil, errors.New("render: headless frame produced no image")
	}
	return img, nil
}

// renderHeadless draws the prepared instances into an offscreen texture, reads
// the pixels back and stores the RGBA image for RenderOffscreen. A frame with
// backdrop blur or a theme wipe uses the same offscreen passes as the window
// and then reads the finished target back.
func (g *GPU) renderHeadless(list *paint.List, width, height int, panels []backdropPanel, blit int, wipe *wipeRequest) error {
	tex, err := g.device.CreateTexture(&wgpu.TextureDescriptor{
		Label:         "headless-target",
		Size:          wgpu.Extent3D{Width: uint32(width), Height: uint32(height), DepthOrArrayLayers: 1},
		MipLevelCount: 1,
		SampleCount:   1,
		Dimension:     gputypes.TextureDimension2D,
		Format:        g.format,
		Usage:         gputypes.TextureUsageRenderAttachment | gputypes.TextureUsageCopySrc,
	})
	if err != nil {
		return err
	}
	defer tex.Release()
	view, err := g.device.CreateTextureView(tex, nil)
	if err != nil {
		return err
	}
	defer view.Release()

	if len(panels) > 0 {
		if err := g.drawBackdrop(list, width, height, panels, blit, wipe, view); err != nil {
			return err
		}
		return g.readHeadless(tex, width, height)
	}
	if wipe != nil {
		if err := g.drawWipe(list, width, height, wipe.at, view); err != nil {
			return err
		}
		return g.readHeadless(tex, width, height)
	}

	enc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return err
	}
	msaa, err := g.ensureMSAA(width, height)
	if err != nil {
		return err
	}
	att := wgpu.RenderPassColorAttachment{
		View:       view,
		LoadOp:     gputypes.LoadOpClear,
		StoreOp:    gputypes.StoreOpStore,
		ClearValue: clearColor(list),
	}
	if msaa != nil {
		att.View, att.ResolveTarget, att.StoreOp = msaa, view, gputypes.StoreOpDiscard
	}
	pass, err := enc.BeginRenderPass(&wgpu.RenderPassDescriptor{
		ColorAttachments: []wgpu.RenderPassColorAttachment{att},
	})
	if err != nil {
		return err
	}
	if len(g.instances) > 0 {
		pass.SetPipeline(g.pipeline)
		pass.SetBindGroup(0, g.bindG, nil)
		pass.SetVertexBuffer(0, g.storage, 0)
		pass.Draw(gputypes.DrawArgs{VertexCount: 6, InstanceCount: uint32(len(g.instances))})
	}
	if err := pass.End(); err != nil {
		return err
	}
	cmdBuf, err := enc.Finish()
	if err != nil {
		return err
	}
	if _, err := g.queue.Submit(cmdBuf); err != nil {
		return fmt.Errorf("render: headless submit: %w", err)
	}
	return g.readHeadless(tex, width, height)
}

// readHeadless copies the finished offscreen texture into an RGBA image.
func (g *GPU) readHeadless(tex *wgpu.Texture, width, height int) error {
	align := 256
	bytesPerRow := ((width*4 + align - 1) / align) * align
	size := uint64(bytesPerRow * height)
	readback, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{
		Label: "headless-readback",
		Size:  size,
		Usage: gputypes.BufferUsageCopyDst | gputypes.BufferUsageMapRead,
	})
	if err != nil {
		return err
	}
	defer readback.Release()

	copyEnc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return err
	}
	copyEnc.CopyTextureToBuffer(tex, readback, []wgpu.BufferTextureCopy{{
		BufferLayout: wgpu.ImageDataLayout{Offset: 0, BytesPerRow: uint32(bytesPerRow), RowsPerImage: uint32(height)},
		TextureBase:  wgpu.ImageCopyTexture{Texture: tex, Aspect: gputypes.TextureAspectAll},
		Size:         wgpu.Extent3D{Width: uint32(width), Height: uint32(height), DepthOrArrayLayers: 1},
	}})
	copyCmd, err := copyEnc.Finish()
	if err != nil {
		return err
	}
	if _, err := g.queue.Submit(copyCmd); err != nil {
		return fmt.Errorf("render: headless copy: %w", err)
	}
	if err := readback.Map(context.Background(), wgpu.MapModeRead, 0, size); err != nil {
		return fmt.Errorf("render: headless map: %w", err)
	}
	mapped, err := readback.MappedRange(0, size)
	if err != nil {
		return err
	}
	src := mapped.Bytes()
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		copy(out.Pix[y*out.Stride:y*out.Stride+width*4], src[y*bytesPerRow:y*bytesPerRow+width*4])
	}
	mapped.Release()
	_ = readback.Unmap()
	g.headlessImage = out
	return nil
}
