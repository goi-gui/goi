//go:build !nogpu

package render

import (
	"context"
	"errors"
	"fmt"
	"unsafe"

	"github.com/gogpu/gputypes"
	"github.com/gogpu/wgpu"
)

const computeHeader = `@group(0) @binding(0) var<storage, read> goiInput: array<f32>;
@group(0) @binding(1) var<storage, read_write> goiOutput: array<f32>;
`

// RunCompute runs a WGSL compute shader over a float32 buffer. goi prepends
// bindings goiInput (storage read) and goiOutput (storage read_write), both
// array<f32>; the source must define a compute entry point named "main" and
// may use arrayLength(&goiInput)/arrayLength(&goiOutput). dispatch is the
// workgroup count per axis (use 0 to compute ceil(outputLen/64) on X). The
// output buffer is read back and returned as float32 values.
func (g *GPU) RunCompute(source string, input []float32, outputLen int, dispatchX, dispatchY, dispatchZ uint32) ([]float32, error) {
	if g == nil || g.closed {
		return nil, errors.New("render: renderer is closed")
	}
	if source == "" || outputLen <= 0 {
		return nil, errors.New("render: compute shader and positive output length required")
	}
	if len(input) == 0 {
		input = make([]float32, 1)
	}
	inBytes := alignUp(len(input)*4, 16)
	outBytes := alignUp(outputLen*4, 16)
	inData := make([]byte, inBytes)
	for i, v := range input {
		*(*float32)(unsafe.Pointer(&inData[i*4])) = v
	}
	makeBuf := func(label string, size uint64, usage gputypes.BufferUsage, data []byte) (*wgpu.Buffer, error) {
		b, err := g.device.CreateBuffer(&wgpu.BufferDescriptor{Label: label, Size: size, Usage: usage})
		if err != nil {
			return nil, err
		}
		if len(data) > 0 {
			if err := g.queue.WriteBuffer(b, 0, data); err != nil {
				b.Release()
				return nil, err
			}
		}
		return b, nil
	}
	inBuf, err := makeBuf("compute-input", uint64(inBytes), gputypes.BufferUsageStorage|gputypes.BufferUsageCopyDst, inData)
	if err != nil {
		return nil, fmt.Errorf("compute input: %w", err)
	}
	defer inBuf.Release()
	outBuf, err := makeBuf("compute-output", uint64(outBytes), gputypes.BufferUsageStorage|gputypes.BufferUsageCopySrc|gputypes.BufferUsageCopyDst, nil)
	if err != nil {
		return nil, fmt.Errorf("compute output: %w", err)
	}
	defer outBuf.Release()
	if dispatchY == 0 {
		dispatchY = 1
	}
	if dispatchZ == 0 {
		dispatchZ = 1
	}
	if dispatchX == 0 {
		dispatchX = uint32((outputLen + 63) / 64)
		if dispatchX == 0 {
			dispatchX = 1
		}
	}
	module, err := g.device.CreateShaderModule(&wgpu.ShaderModuleDescriptor{Label: "compute-shader", WGSL: computeHeader + source})
	if err != nil {
		return nil, fmt.Errorf("compute shader: %w", err)
	}
	defer module.Release()
	layout, err := g.device.CreateBindGroupLayout(&wgpu.BindGroupLayoutDescriptor{
		Label: "compute-layout",
		Entries: []gputypes.BindGroupLayoutEntry{
			{Binding: 0, Visibility: gputypes.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeReadOnlyStorage}},
			{Binding: 1, Visibility: gputypes.ShaderStageCompute, Buffer: &gputypes.BufferBindingLayout{Type: gputypes.BufferBindingTypeStorage}},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("compute layout: %w", err)
	}
	defer layout.Release()
	pl, err := g.device.CreatePipelineLayout(&wgpu.PipelineLayoutDescriptor{Label: "compute-pipeline-layout", BindGroupLayouts: []*wgpu.BindGroupLayout{layout}})
	if err != nil {
		return nil, fmt.Errorf("compute pipeline layout: %w", err)
	}
	defer pl.Release()
	pipe, err := g.device.CreateComputePipeline(&wgpu.ComputePipelineDescriptor{
		Label: "compute-pipeline", Layout: pl, Module: module, EntryPoint: "main",
	})
	if err != nil {
		return nil, fmt.Errorf("compute pipeline: %w", err)
	}
	defer pipe.Release()
	bg, err := g.device.CreateBindGroup(&wgpu.BindGroupDescriptor{
		Label: "compute-bind", Layout: layout,
		Entries: []wgpu.BindGroupEntry{
			{Binding: 0, Buffer: inBuf, Size: uint64(inBytes)},
			{Binding: 1, Buffer: outBuf, Size: uint64(outBytes)},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("compute bind group: %w", err)
	}
	defer bg.Release()
	enc, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	pass, err := enc.BeginComputePass(&wgpu.ComputePassDescriptor{})
	if err != nil {
		return nil, err
	}
	pass.SetPipeline(pipe)
	pass.SetBindGroup(0, bg, nil)
	pass.Dispatch(dispatchX, dispatchY, dispatchZ)
	if err := pass.End(); err != nil {
		return nil, err
	}
	cmd, err := enc.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(cmd); err != nil {
		return nil, fmt.Errorf("compute submit: %w", err)
	}
	// Map the storage buffer directly is not allowed; copy to a staging buffer.
	rb, err := makeBuf("compute-readback", uint64(outBytes), gputypes.BufferUsageCopyDst|gputypes.BufferUsageMapRead, nil)
	if err != nil {
		return nil, fmt.Errorf("compute readback: %w", err)
	}
	defer rb.Release()
	ce, err := g.device.CreateCommandEncoder(nil)
	if err != nil {
		return nil, err
	}
	ce.CopyBufferToBuffer(outBuf, 0, rb, 0, uint64(outBytes))
	ccmd, err := ce.Finish()
	if err != nil {
		return nil, err
	}
	if _, err := g.queue.Submit(ccmd); err != nil {
		return nil, fmt.Errorf("compute copy: %w", err)
	}
	if err := rb.Map(context.Background(), wgpu.MapModeRead, 0, uint64(outBytes)); err != nil {
		return nil, fmt.Errorf("compute map: %w", err)
	}
	mapped, err := rb.MappedRange(0, uint64(outBytes))
	if err != nil {
		return nil, err
	}
	raw := mapped.Bytes()
	out := make([]float32, outputLen)
	copy(unsafe.Slice((*float32)(unsafe.Pointer(&out[0])), outputLen), unsafe.Slice((*float32)(unsafe.Pointer(&raw[0])), outputLen))
	mapped.Release()
	_ = rb.Unmap()
	return out, nil
}

func alignUp(n, a int) int {
	if a <= 1 {
		return n
	}
	return (n + a - 1) / a * a
}
