package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
)

// scaleImage shrinks img with nearest-neighbor sampling when it is wider than
// maxWidth. Images already within the limit are returned unchanged.
func scaleImage(img image.Image, maxWidth int) image.Image {
	if img == nil || maxWidth <= 0 {
		return img
	}
	bounds := img.Bounds()
	sourceWidth := bounds.Dx()
	sourceHeight := bounds.Dy()
	if sourceWidth <= maxWidth || sourceHeight <= 0 {
		return img
	}
	width := maxWidth
	height := sourceHeight * maxWidth / sourceWidth
	if height < 1 {
		height = 1
	}

	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sourceY := bounds.Min.Y + y*sourceHeight/height
		for x := 0; x < width; x++ {
			sourceX := bounds.Min.X + x*sourceWidth/width
			r, g, b, a := img.At(sourceX, sourceY).RGBA()
			offset := y*dst.Stride + x*4
			dst.Pix[offset] = uint8(r >> 8)
			dst.Pix[offset+1] = uint8(g >> 8)
			dst.Pix[offset+2] = uint8(b >> 8)
			dst.Pix[offset+3] = uint8(a >> 8)
		}
	}
	return dst
}

// encodePNGWithin encodes img as PNG and shrinks it until the payload fits
// maxBytes. It returns the encoded bytes and the image that was encoded.
func encodePNGWithin(img image.Image, maxBytes int) ([]byte, image.Image, error) {
	if img == nil {
		return nil, nil, fmt.Errorf("no image to encode")
	}
	current := img
	for attempt := 0; attempt < 8; attempt++ {
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, current); err != nil {
			return nil, nil, err
		}
		data := buffer.Bytes()
		if maxBytes <= 0 || len(data) <= maxBytes {
			return data, current, nil
		}
		bounds := current.Bounds()
		width := bounds.Dx() * 3 / 4
		if width < 64 {
			break
		}
		current = scaleImage(current, width)
	}
	return nil, nil, fmt.Errorf("screenshot exceeds %d bytes even after downscaling", maxBytes)
}
