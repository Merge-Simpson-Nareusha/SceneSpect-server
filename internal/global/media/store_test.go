package media

import (
	"image"
	"image/color"
	"math"
	"testing"
)

func TestDecodedImageBytesByColorModel(t *testing.T) {
	cases := []struct {
		model color.Model
		want  int64
	}{
		{color.GrayModel, 100}, {color.Gray16Model, 200}, {color.YCbCrModel, 300},
		{color.NRGBAModel, 400}, {color.CMYKModel, 400}, {color.RGBA64Model, 800},
		{color.Palette{color.Black, color.White}, 100}, {color.AlphaModel, 800},
	}
	for _, tc := range cases {
		if got := decodedImageBytes(image.Config{ColorModel: tc.model, Width: 10, Height: 10}); got != tc.want {
			t.Errorf("%T: got %d want %d", tc.model, got, tc.want)
		}
	}
}

func TestImageDecodeBudgetAlwaysFitsLargestImage(t *testing.T) {
	if got := imageDecodeBudget(math.MaxInt64); got != defaultImageDecodeBudget {
		t.Errorf("no limit: %d", got)
	}
	if got := imageDecodeBudget(450 << 20); got != 150<<20 {
		t.Errorf("450MiB limit: %d", got)
	}
	if got := imageDecodeBudget(64 << 20); got != maxDecodedImageBytes {
		t.Errorf("tiny limit must still fit one max image: %d", got)
	}
}
