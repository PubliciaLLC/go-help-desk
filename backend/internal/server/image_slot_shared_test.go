package server

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Attachments, the logo and the site icon are decoded under ONE limit: with
// every slot of imageWork taken, none of the three decodes until one is given
// back. A limit of its own for any of them would multiply the memory bound.
func TestImageDecoders_ShareOneLimit(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	data := buf.Bytes()

	for _, tc := range []struct {
		name   string
		decode func()
	}{
		{"attachment", func() { _, _, _ = compressImage(data, ".png") }},
		{"logo", func() { _, _ = resizeRasterLogo(data, "png") }},
		{"site icon", func() { _, _, _ = renderIcon(data, "png", image.Config{Width: 4, Height: 4}, "#ffffff") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for range cap(imageWork) {
				imageWork <- struct{}{}
			}
			held := cap(imageWork)
			defer func() {
				for range held {
					<-imageWork
				}
			}()

			done := make(chan struct{})
			go func() { defer close(done); tc.decode() }()
			select {
			case <-done:
				t.Fatal("decoded while every slot was taken")
			case <-time.After(200 * time.Millisecond):
			}

			<-imageWork
			held--
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("still waiting after a slot was given back")
			}
		})
	}
}
