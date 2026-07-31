package automation

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	stdDraw "image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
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
	windowEnd := executor.now()
	if expression := configStringValue(node.Config, "observed_at"); expression != "" {
		observedAt, renderErr := renderValue(expression, run.Context)
		if renderErr != nil {
			return nodeResult{}, renderErr
		}
		parsed, parseErr := time.Parse(time.RFC3339, observedAt)
		if parseErr != nil {
			return nodeResult{}, fmt.Errorf("observed_at must resolve to RFC3339 time: %w", parseErr)
		}
		windowEnd = parsed
	}
	var samples []models.JobHistorySample
	err = executor.repository.db.Where("cluster_id = ? AND job_id = ? AND observed_at > ? AND observed_at <= ?", clusterID, jobID, windowEnd.Add(-window), windowEnd).Order("observed_at ASC").Find(&samples).Error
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
	const scale = 3
	const width, height = 900 * scale, 340 * scale
	const left, right, top, bottom = 72 * scale, 24 * scale, 36 * scale, 56 * scale
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	stdDraw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{248, 250, 252, 255}}, image.Point{}, stdDraw.Src)
	parsedFont, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(parsedFont, &opentype.FaceOptions{Size: 12 * scale, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	plotW, plotH := width-left-right, height-top-bottom
	grid := color.RGBA{220, 226, 234, 255}
	label := color.RGBA{71, 85, 105, 255}
	drawChartText(canvas, face, left, 6*scale, "CPU cores", label)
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
	start, end := samples[0].ObservedAt, samples[len(samples)-1].ObservedAt
	span := end.Sub(start)
	if span <= 0 {
		span = time.Second
	}
	point := func(at time.Time, value float64) (int, int) {
		x := left + int(float64(plotW)*float64(at.Sub(start))/float64(span))
		y := top + plotH - int(math.Max(0, value)/maxValue*float64(plotH))
		return x, y
	}
	for i := 0; i <= 4; i++ {
		value := maxValue * float64(4-i) / 4
		text := formatChartValue(value)
		drawChartText(canvas, face, left-8*scale-chartTextWidth(face, text), top+i*plotH/4-7*scale, text, label)
		at := start.Add(time.Duration(float64(span) * float64(i) / 4))
		timeText := at.Format("15:04")
		x := left + i*plotW/4
		drawLine(canvas, x, top+plotH, x, top+plotH+5, label)
		drawChartText(canvas, face, x-chartTextWidth(face, timeText)/2, top+plotH+12*scale, timeText, label)
	}
	drawLine(canvas, left, top, left, top+plotH, label)
	drawLine(canvas, left, top+plotH, width-right, top+plotH, label)
	requested := color.RGBA{239, 68, 68, 255}
	actual := color.RGBA{37, 99, 235, 255}
	for i := 1; i < len(samples); i++ {
		x1, y1 := point(samples[i-1].ObservedAt, samples[i-1].CPU)
		x2, y2 := point(samples[i].ObservedAt, samples[i].CPU)
		drawLine(canvas, x1, y1, x2, y2, actual)
		if samples[i-1].AllocatedCPU != nil && samples[i].AllocatedCPU != nil {
			x1, y1 = point(samples[i-1].ObservedAt, *samples[i-1].AllocatedCPU)
			x2, y2 = point(samples[i].ObservedAt, *samples[i].AllocatedCPU)
			drawLine(canvas, x1, y1, x2, y2, requested)
		}
	}
	var buffer bytes.Buffer
	output := image.NewRGBA(image.Rect(0, 0, width/scale, height/scale))
	xdraw.CatmullRom.Scale(output, output.Bounds(), canvas, canvas.Bounds(), xdraw.Over, nil)
	if err := png.Encode(&buffer, output); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func formatChartValue(value float64) string {
	if value >= 10 || math.Abs(value-math.Round(value)) < 0.05 {
		return strconv.FormatFloat(value, 'f', 0, 64)
	}
	return strconv.FormatFloat(value, 'f', 1, 64)
}

func drawChartText(img *image.RGBA, face font.Face, x, y int, text string, c color.RGBA) {
	drawer := font.Drawer{Dst: img, Src: image.NewUniform(c), Face: face, Dot: fixed.P(x, y+face.Metrics().Ascent.Ceil())}
	drawer.DrawString(text)
}

func chartTextWidth(face font.Face, text string) int {
	return font.MeasureString(face, text).Ceil()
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
