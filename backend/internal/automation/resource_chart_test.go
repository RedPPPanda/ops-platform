package automation

import (
	"bytes"
	"image/png"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestRenderCPUChartPNG(t *testing.T) {
	requested := 16.0
	now := time.Now()
	samples := []models.JobHistorySample{
		{CPU: 1, AllocatedCPU: &requested, ObservedAt: now},
		{CPU: 3, AllocatedCPU: &requested, ObservedAt: now.Add(time.Minute)},
		{CPU: 2, AllocatedCPU: &requested, ObservedAt: now.Add(2 * time.Minute)},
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
	if image.Bounds().Dx() != 900 || image.Bounds().Dy() != 340 {
		t.Fatalf("unexpected chart size: %v", image.Bounds())
	}
}
