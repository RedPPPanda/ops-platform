package automation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

const (
	defaultNotificationAggregationDelaySeconds = 600
	defaultNotificationAggregationMaxWaits     = 6
)

type notificationAggregationConfig struct {
	Enabled             bool
	GroupKey            string
	DelaySeconds        int
	MaxWaitCycles       int
	ItemTemplate        string
	IncludeInlineImages bool
}

func notificationAggregationFromNode(node Node) notificationAggregationConfig {
	raw, ok := node.Config["aggregation"].(map[string]any)
	if !ok {
		if typed, typedOK := node.Config["aggregation"].(models.JSONB); typedOK {
			raw = typed
		} else {
			raw = map[string]any{
				"enabled": node.Config["aggregation_enabled"], "group_key": node.Config["aggregation_group_key"],
				"delay_seconds": node.Config["aggregation_delay_seconds"], "max_wait_cycles": node.Config["aggregation_max_wait_cycles"],
				"item_template": node.Config["aggregation_item_template"], "include_inline_images": node.Config["aggregation_include_inline_images"],
			}
		}
	}
	config := notificationAggregationConfig{Enabled: truthy(raw["enabled"]), DelaySeconds: defaultNotificationAggregationDelaySeconds, MaxWaitCycles: defaultNotificationAggregationMaxWaits, IncludeInlineImages: true}
	if !config.Enabled {
		return config
	}
	if value := configIntValue(models.JSONB(raw), "delay_seconds", config.DelaySeconds); value > 0 {
		config.DelaySeconds = value
	}
	if value := configIntValue(models.JSONB(raw), "max_wait_cycles", config.MaxWaitCycles); value > 0 {
		config.MaxWaitCycles = value
	}
	config.GroupKey = strings.TrimSpace(fmt.Sprint(raw["group_key"]))
	if config.GroupKey == "<nil>" {
		config.GroupKey = ""
	}
	config.ItemTemplate = strings.TrimSpace(fmt.Sprint(raw["item_template"]))
	if config.ItemTemplate == "<nil>" {
		config.ItemTemplate = ""
	}
	if value, exists := raw["include_inline_images"]; exists && value != nil {
		config.IncludeInlineImages = truthy(value)
	}
	return config
}

func notificationBatchKey(workflowID uint, nodeID, channelKey, groupKey string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d|%s|%s|%s", workflowID, nodeID, channelKey, groupKey)))
	return "automation-batch:" + hex.EncodeToString(sum[:])
}

func appendNotificationBatchItem(items models.JSONB, incoming models.JSONB) models.JSONB {
	result := make(models.JSONB, 0)
	if existing, ok := items["items"].([]any); ok {
		result["items"] = append([]any(nil), existing...)
	} else {
		result["items"] = []any{}
	}
	if additions, ok := incoming["items"].([]any); ok {
		result["items"] = append(result["items"].([]any), additions...)
	}
	return result
}

func notificationBatchItems(items models.JSONB) []models.JSONB {
	values, _ := items["items"].([]any)
	result := make([]models.JSONB, 0, len(values))
	for _, value := range values {
		if item, ok := value.(map[string]any); ok {
			result = append(result, models.JSONB(item))
		}
		if item, ok := value.(models.JSONB); ok {
			result = append(result, item)
		}
	}
	return result
}

var legacyBatchJobKeyPattern = regexp.MustCompile(`(?s)集群：([^<]+).*?作业编号：([^<]+)`)

func notificationBatchItemKey(items models.JSONB) string {
	values := notificationBatchItems(items)
	if len(values) != 1 {
		return ""
	}
	return notificationBatchItemStableKey(values[0])
}

func notificationBatchContainsItemKey(items models.JSONB, key string) bool {
	if key == "" {
		return false
	}
	for _, item := range notificationBatchItems(items) {
		if notificationBatchItemStableKey(item) == key {
			return true
		}
	}
	return false
}

func notificationBatchUniqueItems(items []models.JSONB) []models.JSONB {
	result := make([]models.JSONB, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		key := notificationBatchItemStableKey(item)
		if key != "" {
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
		}
		result = append(result, item)
	}
	return result
}

func notificationBatchItemStableKey(item models.JSONB) string {
	if key := strings.TrimSpace(fmt.Sprint(item["item_key"])); key != "" && key != "<nil>" {
		return key
	}
	body := fmt.Sprint(item["content"])
	match := legacyBatchJobKeyPattern.FindStringSubmatch(body)
	if len(match) == 3 {
		return "legacy:" + strings.TrimSpace(match[1]) + ":" + strings.TrimSpace(match[2])
	}
	return ""
}

func notificationBatchRequest(batch models.AutomationNotificationBatch) (NotificationRequest, error) {
	items := notificationBatchUniqueItems(notificationBatchItems(batch.Items))
	if len(items) == 0 {
		return NotificationRequest{}, fmt.Errorf("notification batch %d has no items", batch.ID)
	}
	subject := batch.Subject
	if len(items) > 1 {
		subject = fmt.Sprintf("%s（%d 个任务）", subject, len(items))
	}
	content, inlineImages := notificationBatchContent(batch.ContentType, items)
	return NotificationRequest{ChannelKey: batch.ChannelKey, Recipient: batch.Recipient, Subject: subject, Content: content, ContentType: batch.ContentType, InlineImages: inlineImages, IdempotencyKey: fmt.Sprintf("automation:batch:%d", batch.ID)}, nil
}

func notificationBatchContent(contentType string, items []models.JSONB) (string, []InlineImage) {
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		parts := make([]string, 0, len(items))
		inlineImages := []InlineImage{}
		for index, item := range items {
			body := strings.TrimSpace(fmt.Sprint(item["content"]))
			if body == "" || body == "<nil>" {
				continue
			}
			for imageIndex, image := range notificationBatchInlineImages(item) {
				originalCID := strings.Trim(strings.TrimSpace(image.ContentID), "<>")
				if originalCID == "" || !strings.Contains(body, "cid:"+originalCID) {
					continue
				}
				image.ContentID = fmt.Sprintf("%s-%d-%d", originalCID, index+1, imageIndex+1)
				body = strings.ReplaceAll(body, "cid:"+originalCID, "cid:"+image.ContentID)
				inlineImages = append(inlineImages, image)
			}
			parts = append(parts, fmt.Sprintf("<section style=\"margin:0 0 24px\"><div style=\"font-weight:600\">任务 %d</div>%s</section>", index+1, body))
		}
		return "<div style=\"font-family:Arial,'Microsoft YaHei',sans-serif;color:#1f2937;line-height:1.7\"><p>您好，以下任务需要您关注：</p><div>" + strings.Join(parts, "") + "</div><p style=\"color:#64748b\">此邮件由系统自动发送，无需回复。</p></div>", inlineImages
	}
	parts := make([]string, 0, len(items))
	for index, item := range items {
		parts = append(parts, fmt.Sprintf("[%d] %s", index+1, strings.TrimSpace(fmt.Sprint(item["content"]))))
	}
	return "以下任务需要您关注：\n\n" + strings.Join(parts, "\n\n"), nil
}

func notificationBatchInlineImages(item models.JSONB) []InlineImage {
	raw, ok := item["inline_images"]
	if !ok || raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var images []InlineImage
	if json.Unmarshal(encoded, &images) != nil {
		return nil
	}
	return images
}

func notificationBatchItemContent(template, fallback string, context models.JSONB, htmlOutput bool) (string, error) {
	if template == "" {
		return fallback, nil
	}
	if htmlOutput {
		return renderHTMLTemplateString(template, context)
	}
	return renderTemplateString(template, context)
}

func notificationAggregationDelay(config notificationAggregationConfig) time.Duration {
	return time.Duration(config.DelaySeconds) * time.Second
}
