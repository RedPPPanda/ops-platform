package automation

import (
	"bytes"
	"image/png"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestRenderCPUChartPNG(t *testing.T) {
	requested := 16.0
	samples := []models.JobHistorySample{
		{CPU: 1, AllocatedCPU: &requested},
		{CPU: 3, AllocatedCPU: &requested},
		{CPU: 2, AllocatedCPU: &requested},
	}

	data, err := renderCPUChartPNG(samples)
	if err != nil {
		t.Fatalf("render chart: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		t.Fatal("chart is not a PNG image")
	}
	image, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode chart: %v", err)
	}
	if image.Bounds().Dx() != 900 || image.Bounds().Dy() != 320 {
		t.Fatalf("unexpected chart size: %v", image.Bounds())
	}
}
