package automation

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func (executor *Executor) renderResourceChart(run *models.AutomationWorkflowRun, node Node) (nodeResult, error) {
	jobID, err := renderValue(configStringValue(node.Config, "job_id"), run.Context)
	if err != nil {
		return nodeResult{}, err
	}
	clusterText, err := renderValue(configStringValue(node.Config, "cluster_id"), run.Context)
	if err != nil {
		return nodeResult{}, err
	}
	clusterID, err := strconv.ParseUint(clusterText, 10, 64)
	if err != nil || clusterID == 0 {
		return nodeResult{}, fmt.Errorf("cluster_id must resolve to a positive integer")
	}
	ruleKey, err := renderValue(configStringValue(node.Config, "alert_rule_key"), run.Context)
	if err != nil {
		return nodeResult{}, err
	}
	window := 6 * time.Hour
	windowLabel := "最近 6 小时"
	if strings.TrimSpace(ruleKey) == "job-health-overloaded-sustained" {
		window = 30 * time.Minute
		windowLabel = "连续 30 分钟"
	}
	var samples []models.JobHistorySample
	err = executor.repository.db.Where("cluster_id = ? AND job_id = ? AND observed_at >= ?", clusterID, jobID, executor.now().Add(-window)).Order("observed_at ASC").Find(&samples).Error
	if err != nil {
		return nodeResult{}, err
	}
	if len(samples) < 2 {
		return nodeResult{}, fmt.Errorf("resource chart requires at least two samples")
	}
	data, err := renderCPUChartPNG(samples)
	if err != nil {
		return nodeResult{}, err
	}
	return nodeResult{Route: "success", Output: models.JSONB{
		"data_base64": base64.StdEncoding.EncodeToString(data), "content_id": "job-resource-chart",
		"filename": "job-resource-usage.png", "window_label": windowLabel, "sample_count": len(samples),
	}}, nil
}

func renderCPUChartPNG(samples []models.JobHistorySample) ([]byte, error) {
	const width, height, left, right, top, bottom = 900, 320, 54, 24, 24, 38
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{248, 250, 252, 255}}, image.Point{}, draw.Src)
	plotW, plotH := width-left-right, height-top-bottom
	grid := color.RGBA{220, 226, 234, 255}
	for i := 0; i <= 4; i++ {
		y := top + i*plotH/4
		drawLine(canvas, left, y, width-right, y, grid)
	}
	maxValue := 0.0
	for _, sample := range samples {
		maxValue = math.Max(maxValue, sample.CPU)
		if sample.AllocatedCPU != nil {
			maxValue = math.Max(maxValue, *sample.AllocatedCPU)
		}
	}
	if maxValue <= 0 {
		maxValue = 1
	}
	point := func(index int, value float64) (int, int) {
		x := left + index*plotW/(len(samples)-1)
		y := top + plotH - int(math.Max(0, value)/maxValue*float64(plotH))
		return x, y
	}
	requested := color.RGBA{239, 68, 68, 255}
	actual := color.RGBA{37, 99, 235, 255}
	for i := 1; i < len(samples); i++ {
		x1, y1 := point(i-1, samples[i-1].CPU)
		x2, y2 := point(i, samples[i].CPU)
		drawLine(canvas, x1, y1, x2, y2, actual)
		if samples[i-1].AllocatedCPU != nil && samples[i].AllocatedCPU != nil {
			x1, y1 = point(i-1, *samples[i-1].AllocatedCPU)
			x2, y2 = point(i, *samples[i].AllocatedCPU)
			drawLine(canvas, x1, y1, x2, y2, requested)
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, canvas); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx, dy := intAbs(x1-x0), -intAbs(y1-y0)
	sx, sy := -1, -1
	if x0 < x1 {
		sx = 1
	}
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		for ox := -1; ox <= 1; ox++ {
			if image.Pt(x0+ox, y0).In(img.Bounds()) {
				img.SetRGBA(x0+ox, y0, c)
			}
		}
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 >= dy {
			err += dy
			x0 += sx
		}
		if e2 <= dx {
			err += dx
			y0 += sy
		}
	}
}

func intAbs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
