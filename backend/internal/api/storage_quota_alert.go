package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultStorageQuotaAlertThreshold = 0.8
	defaultStorageQuotaAlertCooldown  = 7 * 24 * time.Hour
	defaultStorageQuotaSampleMaxAge   = 15 * time.Minute
	storageQuotaDevelopmentEmail      = "jiahao@runyuchina.com"
)

type StorageQuotaAlertEvaluationResult struct {
	Evaluated       int
	Sent            int
	CooldownSkipped int
	ActiveSkipped   int
	MissingOrFailed int
	StaleOrInvalid  int
}

type storageQuotaAlertAction string

const (
	storageQuotaAlertSend     storageQuotaAlertAction = "send"
	storageQuotaAlertRearm    storageQuotaAlertAction = "rearm"
	storageQuotaAlertCooldown storageQuotaAlertAction = "cooldown"
	storageQuotaAlertActive   storageQuotaAlertAction = "active"
)

type storageQuotaAlertDecision struct {
	Action   storageQuotaAlertAction
	Sequence int64
}

// EvaluateStorageQuotaAlerts evaluates the already archived GPFS quota rows.
// It intentionally does not query Prometheus a second time: storage quota
// archive remains the single source of truth for this feature.
func EvaluateStorageQuotaAlerts(ctx context.Context, config models.JSONB) (StorageQuotaAlertEvaluationResult, error) {
	config = ensureJSONB(config)
	policy := configObjectFromJSONB(config, "policy")
	queryConfig := configObjectFromJSONB(config, "query")
	notification := configObjectFromJSONB(config, "notification")
	source := configObjectFromJSONB(config, "source")
	if !boolFromAnyWithDefault(policy["enabled"], true) {
		return StorageQuotaAlertEvaluationResult{}, nil
	}

	usageField := configString(queryConfig, "usage_field", "block_usage_ratio")
	if usageField != "block_usage_ratio" {
		return StorageQuotaAlertEvaluationResult{}, fmt.Errorf("unsupported storage quota alert usage field: %s", usageField)
	}
	threshold := configFloat(policy, "threshold_ratio", defaultStorageQuotaAlertThreshold)
	if threshold < 0 || threshold > 1 || math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		return StorageQuotaAlertEvaluationResult{}, fmt.Errorf("storage quota alert threshold_ratio must be between 0 and 1")
	}
	cooldownSeconds := configInt(policy, "cooldown_seconds", int(defaultStorageQuotaAlertCooldown/time.Second))
	if cooldownSeconds < 0 {
		return StorageQuotaAlertEvaluationResult{}, fmt.Errorf("storage quota alert cooldown_seconds cannot be negative")
	}
	sampleMaxAgeSeconds := configInt(policy, "sample_max_age_seconds", int(defaultStorageQuotaSampleMaxAge/time.Second))
	if sampleMaxAgeSeconds <= 0 {
		return StorageQuotaAlertEvaluationResult{}, fmt.Errorf("storage quota alert sample_max_age_seconds must be positive")
	}
	channelKey := configString(notification, "channel_key", "ops-email")
	connectorKey := configString(notification, "email_connector_key", "ustc-email-lookup")
	subject := configString(notification, "subject", "GPFS 用户存储用量告警")
	contentType := configString(notification, "content_type", "text/plain; charset=UTF-8")
	clusterCodes := configStringListValue(source["cluster_codes"])

	now := time.Now()
	query := database.DB.Model(&models.StorageQuotaSample{}).
		Preload("Cluster").
		Where("object_type = ? AND last_collected_at >= ?", "user", now.Add(-time.Duration(sampleMaxAgeSeconds)*time.Second)).
		Order("cluster_id ASC, filesystem ASC, fileset ASC, object_name ASC")
	if len(clusterCodes) > 0 {
		var clusters []models.Cluster
		if err := database.DB.Where("code IN ?", clusterCodes).Find(&clusters).Error; err != nil {
			return StorageQuotaAlertEvaluationResult{}, err
		}
		clusterIDs := make([]uint, 0, len(clusters))
		for _, cluster := range clusters {
			clusterIDs = append(clusterIDs, cluster.ID)
		}
		if len(clusterIDs) == 0 {
			return StorageQuotaAlertEvaluationResult{}, nil
		}
		query = query.Where("cluster_id IN ?", clusterIDs)
	}

	var samples []models.StorageQuotaSample
	if err := query.Find(&samples).Error; err != nil {
		return StorageQuotaAlertEvaluationResult{}, err
	}
	result := StorageQuotaAlertEvaluationResult{}
	cooldown := time.Duration(cooldownSeconds) * time.Second
	for _, sample := range samples {
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		default:
		}
		result.Evaluated++
		if sample.BlockUsageRatio == nil || !validStorageQuotaRatio(*sample.BlockUsageRatio) {
			result.StaleOrInvalid++
			continue
		}
		decision, err := prepareStorageQuotaAlert(sample, *sample.BlockUsageRatio, threshold, cooldown, now)
		if err != nil {
			return result, err
		}
		switch decision.Action {
		case storageQuotaAlertRearm:
			continue
		case storageQuotaAlertCooldown:
			result.CooldownSkipped++
			continue
		case storageQuotaAlertActive:
			result.ActiveSkipped++
			continue
		case storageQuotaAlertSend:
			// Continue below.
		default:
			return result, fmt.Errorf("unknown storage quota alert action: %s", decision.Action)
		}

		deliveryID, sentAt, sendErr := sendStorageQuotaAlert(ctx, sample, connectorKey, channelKey, subject, contentType, threshold, decision.Sequence)
		if sendErr != nil {
			result.MissingOrFailed++
			if recordErr := recordStorageQuotaAlertError(sample, decision.Sequence, sendErr); recordErr != nil {
				return result, recordErr
			}
			log.Printf("storage quota alert skipped for %s: %v", storageQuotaAlertIdentity(sample), sendErr)
			continue
		}
		if err := finalizeStorageQuotaAlert(sample, decision.Sequence, sentAt, deliveryID); err != nil {
			return result, err
		}
		result.Sent++
	}
	return result, nil
}

func validStorageQuotaRatio(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func storageQuotaAlertDecisionForState(state models.StorageQuotaAlertState, ratio float64, threshold float64, cooldown time.Duration, now time.Time) storageQuotaAlertDecision {
	if ratio < threshold {
		return storageQuotaAlertDecision{Action: storageQuotaAlertRearm}
	}
	if state.PendingSequence != nil && *state.PendingSequence > 0 {
		return storageQuotaAlertDecision{Action: storageQuotaAlertSend, Sequence: *state.PendingSequence}
	}
	if !state.Armed {
		return storageQuotaAlertDecision{Action: storageQuotaAlertActive}
	}
	if state.LastAlertSentAt != nil && now.Sub(*state.LastAlertSentAt) < cooldown {
		return storageQuotaAlertDecision{Action: storageQuotaAlertCooldown}
	}
	return storageQuotaAlertDecision{Action: storageQuotaAlertSend, Sequence: state.AlertSequence + 1}
}

func prepareStorageQuotaAlert(sample models.StorageQuotaSample, ratio float64, threshold float64, cooldown time.Duration, now time.Time) (storageQuotaAlertDecision, error) {
	var decision storageQuotaAlertDecision
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var state models.StorageQuotaAlertState
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(storageQuotaAlertIdentityQuery(sample)).First(&state).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			state = models.StorageQuotaAlertState{
				ClusterID:  sample.ClusterID,
				Filesystem: sample.Filesystem,
				Fileset:    sample.Fileset,
				ObjectType: sample.ObjectType,
				ObjectName: sample.ObjectName,
				ObjectID:   sample.ObjectID,
				Armed:      true,
			}
		}
		state.ObjectID = sample.ObjectID
		state.LastUsageRatio = floatPtr(ratio)
		observedAt := sample.LastCollectedAt
		if observedAt.IsZero() {
			observedAt = now
		}
		state.LastObservedAt = &observedAt
		decision = storageQuotaAlertDecisionForState(state, ratio, threshold, cooldown, now)
		switch decision.Action {
		case storageQuotaAlertRearm:
			state.Armed = true
			state.LastBelowThresholdAt = &observedAt
			state.LastError = ""
		case storageQuotaAlertSend:
			state.Armed = true
			if state.PendingSequence == nil {
				sequence := decision.Sequence
				state.PendingSequence = &sequence
			}
			state.LastError = ""
		}
		if state.ID == 0 {
			return tx.Create(&state).Error
		}
		return tx.Save(&state).Error
	})
	return decision, err
}

func finalizeStorageQuotaAlert(sample models.StorageQuotaSample, sequence int64, sentAt time.Time, deliveryID uint) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var state models.StorageQuotaAlertState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(storageQuotaAlertIdentityQuery(sample)).First(&state).Error; err != nil {
			return err
		}
		if state.PendingSequence == nil || *state.PendingSequence != sequence {
			return nil
		}
		state.AlertSequence = sequence
		state.PendingSequence = nil
		state.LastAlertSentAt = &sentAt
		if deliveryID > 0 {
			state.LastDeliveryID = &deliveryID
		}
		// A valid below-threshold observation that happened after the actual
		// successful send immediately re-arms the next cycle. A low value seen
		// before this send belongs to the current cycle and cannot re-arm it.
		state.Armed = state.LastBelowThresholdAt != nil && state.LastBelowThresholdAt.After(sentAt)
		state.LastError = ""
		return tx.Save(&state).Error
	})
}

func recordStorageQuotaAlertError(sample models.StorageQuotaSample, sequence int64, sendErr error) error {
	message := truncateNotificationText(sendErr.Error(), 4096)
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var state models.StorageQuotaAlertState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(storageQuotaAlertIdentityQuery(sample)).First(&state).Error; err != nil {
			return err
		}
		if state.PendingSequence == nil || *state.PendingSequence != sequence {
			return nil
		}
		state.LastError = message
		return tx.Save(&state).Error
	})
}

func sendStorageQuotaAlert(ctx context.Context, sample models.StorageQuotaSample, connectorKey string, channelKey string, subject string, contentType string, threshold float64, sequence int64) (uint, time.Time, error) {
	sender := NewExtensionNotificationSender(database.DB)
	result, err := sender.Send(ctx, extensions.NotificationRequest{
		ExtensionKey:          "gpfs-storage-quota",
		RuleKey:               "storage-quota-usage",
		GroupKey:              storageQuotaAlertIdentity(sample),
		IdempotencyKey:        storageQuotaAlertDeliveryKey(sample, sequence),
		Recipients:            []extensions.RecipientRef{{Type: "user", Key: strings.TrimSpace(sample.ObjectName)}},
		Subject:               subject,
		Content:               storageQuotaAlertContent(sample, threshold),
		ContentType:           contentType,
		RepeatIntervalSeconds: int(defaultStorageQuotaAlertCooldown / time.Second),
		Metadata: models.JSONB{
			"channel_key":         channelKey,
			"email_connector_key": connectorKey,
		},
	})
	if err != nil {
		return 0, time.Time{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(result.Status), "success") {
		return 0, time.Time{}, fmt.Errorf("notification delivery did not succeed: %s", strings.TrimSpace(result.Status))
	}
	deliveryID := result.DeliveryID
	if deliveryID == 0 {
		return 0, time.Time{}, fmt.Errorf("notification delivery returned no delivery id")
	}
	var delivery models.AlertNotificationDelivery
	if err := database.DB.Where("id = ?", deliveryID).First(&delivery).Error; err != nil {
		return 0, time.Time{}, err
	}
	if delivery.Status != "success" {
		return 0, time.Time{}, fmt.Errorf("notification delivery %d has status %s", deliveryID, delivery.Status)
	}
	sentAt := time.Now().UTC()
	if result.SentAt != nil {
		sentAt = result.SentAt.UTC()
	} else if delivery.SentAt != nil {
		sentAt = delivery.SentAt.UTC()
	}
	return deliveryID, sentAt, nil
}

func loadStorageQuotaAlertChannel(channelKey string) (models.AlertNotificationChannel, error) {
	channelKey = strings.TrimSpace(channelKey)
	if channelKey == "" {
		return models.AlertNotificationChannel{}, fmt.Errorf("storage quota alert notification channel is empty")
	}
	var channel models.AlertNotificationChannel
	if err := database.DB.Where("(key = ? OR definition_key = ?) AND enabled = ?", channelKey, channelKey, true).Order("id DESC").First(&channel).Error; err != nil {
		return models.AlertNotificationChannel{}, fmt.Errorf("enabled notification channel not found: %s", channelKey)
	}
	switch strings.ToLower(strings.TrimSpace(channel.Type)) {
	case "email", "webhook":
		return channel, nil
	default:
		return models.AlertNotificationChannel{}, fmt.Errorf("storage quota alert channel %s must be email or webhook, got %s", channelKey, channel.Type)
	}
}

func resolveStorageQuotaAlertRecipient(ctx context.Context, username string, connectorKey string) (string, error) {
	username = strings.TrimSpace(username)
	connectorKey = strings.TrimSpace(connectorKey)
	if username == "" {
		return "", fmt.Errorf("storage quota alert username is empty")
	}
	if connectorKey == "" {
		return "", fmt.Errorf("storage quota alert email connector is empty")
	}
	var config models.UserEmailSyncConfig
	if err := database.DB.Where("key = ? AND enabled = ?", connectorKey, true).First(&config).Error; err != nil {
		return "", fmt.Errorf("enabled email connector not found: %s", connectorKey)
	}
	endpoint, err := url.Parse(strings.TrimSpace(config.URL))
	if err != nil || endpoint.Scheme == "" || endpoint.Hostname() == "" {
		return "", fmt.Errorf("email connector %s has an invalid endpoint", connectorKey)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return "", fmt.Errorf("email connector %s has an unsupported endpoint scheme", connectorKey)
	}
	integration := NewAutomationIntegration(database.DB)
	output, found, err := integration.ResolveUserEmail(ctx, username, connectorKey)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("user email not found from connector: %s", username)
	}
	email := strings.TrimSpace(fmt.Sprint(output["email"]))
	address, err := mail.ParseAddress(email)
	if err != nil || strings.TrimSpace(address.Address) == "" {
		return "", fmt.Errorf("connector returned an invalid email for user: %s", username)
	}
	if storageQuotaAlertEndpointIsLoopback(endpoint) && !strings.EqualFold(address.Address, storageQuotaDevelopmentEmail) {
		return "", fmt.Errorf("loopback email connector returned an unexpected recipient")
	}
	return address.Address, nil
}

func storageQuotaAlertEndpointIsLoopback(endpoint *url.URL) bool {
	host := strings.ToLower(strings.TrimSpace(endpoint.Hostname()))
	if host == "localhost" {
		return true
	}
	if parsed := net.ParseIP(host); parsed != nil {
		return parsed.IsLoopback()
	}
	return false
}

func storageQuotaAlertContent(sample models.StorageQuotaSample, threshold float64) string {
	cluster := strings.TrimSpace(sample.Cluster.Code)
	if cluster == "" {
		cluster = strings.TrimSpace(sample.Cluster.Name)
	}
	if cluster == "" {
		cluster = fmt.Sprintf("cluster-%d", sample.ClusterID)
	}
	ratio := float64(0)
	if sample.BlockUsageRatio != nil {
		ratio = *sample.BlockUsageRatio
	}
	observedAt := sample.LastCollectedAt
	if observedAt.IsZero() {
		observedAt = sample.ObservedAt
	}
	return fmt.Sprintf(
		"您好，\n\n系统检测到您的 GPFS 存储容量使用率已达到告警阈值。\n\n集群：%s\n文件系统：%s\nFileset：%s\n用户：%s\n当前容量使用率：%.2f%%\n告警阈值：%.2f%%\n容量已用：%s\n容量硬限额：%s\n数据时间：%s\n\n请及时清理或调整存储数据。此通知由系统自动发送，请勿直接回复。",
		cluster,
		sample.Filesystem,
		sample.Fileset,
		sample.ObjectName,
		ratio*100,
		threshold*100,
		storageQuotaFloatText(sample.BlockUsageBytes),
		storageQuotaFloatText(sample.BlockLimitBytes),
		observedAt.Format(time.RFC3339),
	)
}

func storageQuotaFloatText(value *float64) string {
	if value == nil {
		return "未知"
	}
	return fmt.Sprintf("%.0f", *value)
}

func storageQuotaAlertIdentityQuery(sample models.StorageQuotaSample) map[string]any {
	return map[string]any{
		"cluster_id":  sample.ClusterID,
		"filesystem":  sample.Filesystem,
		"fileset":     sample.Fileset,
		"object_type": sample.ObjectType,
		"object_name": sample.ObjectName,
	}
}

func storageQuotaAlertIdentity(sample models.StorageQuotaSample) string {
	return fmt.Sprintf("cluster=%d/filesystem=%s/fileset=%s/object_type=%s/object_name=%s", sample.ClusterID, sample.Filesystem, sample.Fileset, sample.ObjectType, sample.ObjectName)
}

func storageQuotaAlertDeliveryKey(sample models.StorageQuotaSample, sequence int64) string {
	digest := sha256.Sum256([]byte(storageQuotaAlertIdentity(sample)))
	return fmt.Sprintf("gpfs-storage-quota-alert:%x:%d", digest[:], sequence)
}

func storageQuotaAlertUint(value any) uint {
	switch typed := value.(type) {
	case uint:
		return typed
	case int:
		if typed > 0 {
			return uint(typed)
		}
	case int64:
		if typed > 0 {
			return uint(typed)
		}
	case float64:
		if typed > 0 {
			return uint(typed)
		}
	case string:
		var parsed uint
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%d", &parsed); err == nil {
			return parsed
		}
	}
	return 0
}

func floatPtr(value float64) *float64 {
	return &value
}
