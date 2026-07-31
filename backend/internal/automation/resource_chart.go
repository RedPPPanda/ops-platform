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
	const width, height, left, right, top, bottom = 900, 340, 72, 24, 36, 56
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.RGBA{248, 250, 252, 255}}, image.Point{}, draw.Src)
	plotW, plotH := width-left-right, height-top-bottom
	grid := color.RGBA{220, 226, 234, 255}
	label := color.RGBA{71, 85, 105, 255}
	drawBitmapText(canvas, left, 6, "CPU CORES", label, 2)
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
		drawBitmapText(canvas, left-8-bitmapTextWidth(text, 2), top+i*plotH/4-7, text, label, 2)
		at := start.Add(time.Duration(float64(span) * float64(i) / 4))
		timeText := at.Format("15:04")
		x := left + i*plotW/4
		drawLine(canvas, x, top+plotH, x, top+plotH+5, label)
		drawBitmapText(canvas, x-bitmapTextWidth(timeText, 2)/2, top+plotH+12, timeText, label, 2)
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
	if err := png.Encode(&buffer, canvas); err != nil {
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

var bitmapGlyphs = map[rune][]string{
	'0': {"111", "101", "101", "101", "111"}, '1': {"010", "110", "010", "010", "111"},
	'2': {"111", "001", "111", "100", "111"}, '3': {"111", "001", "111", "001", "111"},
	'4': {"101", "101", "111", "001", "001"}, '5': {"111", "100", "111", "001", "111"},
	'6': {"111", "100", "111", "101", "111"}, '7': {"111", "001", "010", "010", "010"},
	'8': {"111", "101", "111", "101", "111"}, '9': {"111", "101", "111", "001", "111"},
	':': {"0", "1", "0", "1", "0"}, '.': {"0", "0", "0", "0", "1"}, '-': {"000", "000", "111", "000", "000"},
	'C': {"111", "100", "100", "100", "111"}, 'P': {"110", "101", "110", "100", "100"},
	'U': {"101", "101", "101", "101", "111"}, 'O': {"111", "101", "101", "101", "111"},
	'R': {"110", "101", "110", "101", "101"}, 'E': {"111", "100", "110", "100", "111"},
	'S': {"111", "100", "111", "001", "111"}, ' ': {"0", "0", "0", "0", "0"},
}

func drawBitmapText(img *image.RGBA, x, y int, text string, c color.RGBA, scale int) {
	for _, character := range text {
		glyph, ok := bitmapGlyphs[character]
		if !ok {
			glyph = bitmapGlyphs[' ']
		}
		for row, pixels := range glyph {
			for column, pixel := range pixels {
				if pixel == '1' {
					draw.Draw(img, image.Rect(x+column*scale, y+row*scale, x+(column+1)*scale, y+(row+1)*scale), &image.Uniform{C: c}, image.Point{}, draw.Src)
				}
			}
		}
		x += (len(glyph[0]) + 1) * scale
	}
}

func bitmapTextWidth(text string, scale int) int {
	width := 0
	for _, character := range text {
		glyph, ok := bitmapGlyphs[character]
		if !ok {
			glyph = bitmapGlyphs[' ']
		}
		width += (len(glyph[0]) + 1) * scale
	}
	return width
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
