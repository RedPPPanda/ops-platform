package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UserEmailSyncConfigRequest struct {
	Key            string       `json:"key"`
	Name           string       `json:"name"`
	Enabled        *bool        `json:"enabled"`
	URL            string       `json:"url"`
	Method         string       `json:"method"`
	Headers        models.JSONB `json:"headers"`
	RequestBody    string       `json:"request_body"`
	UserQueryParam string       `json:"user_query_param"`
	TimeoutSeconds int          `json:"timeout_seconds"`
	ItemsPath      string       `json:"items_path"`
	UsernamePath   string       `json:"username_path"`
	EmailPath      string       `json:"email_path"`
	DisableMissing bool         `json:"disable_missing"`
}

type UserEmailSyncResult struct {
	TotalCount    int    `json:"total_count"`
	CreatedCount  int    `json:"created_count"`
	UpdatedCount  int    `json:"updated_count"`
	DisabledCount int    `json:"disabled_count"`
	Message       string `json:"message"`
}

type UserEmailSyncOneRequest struct {
	Username string `json:"username"`
	ConfigID uint   `json:"config_id"`
}

func GetUserEmailSyncConfig(c *gin.Context) {
	config, err := defaultUserEmailSyncConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load user email sync config failed"})
		return
	}
	c.JSON(http.StatusOK, userEmailSyncConfigForResponse(config, requestHasPermission(c, "alert_notification_write_channel")))
}

func ListUserEmailSyncConfigs(c *gin.Context) {
	var configs []models.UserEmailSyncConfig
	if err := database.DB.Order("key ASC").Find(&configs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user email sync configs failed"})
		return
	}
	includeSensitive := requestHasPermission(c, "alert_notification_write_channel")
	items := make([]models.UserEmailSyncConfig, 0, len(configs))
	for _, config := range configs {
		items = append(items, userEmailSyncConfigForResponse(config, includeSensitive))
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func CreateUserEmailSyncConfig(c *gin.Context) {
	var req UserEmailSyncConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item := models.UserEmailSyncConfig{
		Key:     strings.TrimSpace(req.Key),
		Name:    defaultString(strings.TrimSpace(req.Name), strings.TrimSpace(req.Key)),
		Headers: models.JSONB{},
		Method:  "GET",
		Enabled: false,
	}
	if item.Key == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "key is required"})
		return
	}
	next, err := userEmailSyncConfigFromRequest(item, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Create(&next).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create user email sync config failed"})
		return
	}
	c.JSON(http.StatusCreated, userEmailSyncConfigForResponse(next, true))
}

func UpdateUserEmailSyncConfigByID(c *gin.Context) {
	var existing models.UserEmailSyncConfig
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user email sync config not found"})
		return
	}
	var req UserEmailSyncConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	next, err := userEmailSyncConfigFromRequest(existing, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if key := strings.TrimSpace(req.Key); key != "" {
		next.Key = key
	}
	if err := database.DB.Save(&next).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update user email sync config failed"})
		return
	}
	c.JSON(http.StatusOK, userEmailSyncConfigForResponse(next, true))
}

func DeleteUserEmailSyncConfig(c *gin.Context) {
	var existing models.UserEmailSyncConfig
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user email sync config not found"})
		return
	}
	if existing.Key == "default" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "default sync config cannot be deleted"})
		return
	}
	if err := database.DB.Delete(&existing).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete user email sync config failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func UpdateUserEmailSyncConfig(c *gin.Context) {
	var req UserEmailSyncConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	config, err := defaultUserEmailSyncConfig()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load user email sync config failed"})
		return
	}
	next, err := userEmailSyncConfigFromRequest(config, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Save(&next).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update user email sync config failed"})
		return
	}
	c.JSON(http.StatusOK, userEmailSyncConfigForResponse(next, true))
}

func RunUserEmailSync(c *gin.Context) {
	result, err := SyncUserEmailsNow(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "result": result})
		return
	}
	c.JSON(http.StatusOK, result)
}

func RunUserEmailSyncOne(c *gin.Context) {
	var req UserEmailSyncOneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username is required"})
		return
	}
	result, err := SyncUserEmailOneNow(c.Request.Context(), username, req.ConfigID)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "result": result})
		return
	}
	c.JSON(http.StatusOK, result)
}

func ListUserEmailSyncRuns(c *gin.Context) {
	page, pageSize := pagination(c)
	var total int64
	query := database.DB.Model(&models.UserEmailSyncRun{})
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user email sync runs failed"})
		return
	}
	var items []models.UserEmailSyncRun
	if err := query.Order("started_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user email sync runs failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func SyncUserEmailsNow(ctx context.Context) (UserEmailSyncResult, error) {
	configs, err := enabledUserEmailSyncConfigs()
	if err != nil {
		return UserEmailSyncResult{}, err
	}
	if len(configs) == 0 {
		config, err := defaultUserEmailSyncConfig()
		if err != nil {
			return UserEmailSyncResult{}, err
		}
		configs = []models.UserEmailSyncConfig{config}
	}
	total := UserEmailSyncResult{}
	for _, config := range configs {
		result, err := syncUserEmailConfigNow(ctx, config, "")
		total.TotalCount += result.TotalCount
		total.CreatedCount += result.CreatedCount
		total.UpdatedCount += result.UpdatedCount
		total.DisabledCount += result.DisabledCount
		if err != nil {
			return total, err
		}
	}
	total.Message = fmt.Sprintf("total=%d created=%d updated=%d disabled=%d", total.TotalCount, total.CreatedCount, total.UpdatedCount, total.DisabledCount)
	return total, nil
}

func SyncUserEmailOneNow(ctx context.Context, username string, configID uint) (UserEmailSyncResult, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return UserEmailSyncResult{}, fmt.Errorf("username is required")
	}
	configs, err := enabledUserEmailSyncConfigs()
	if err != nil {
		return UserEmailSyncResult{}, err
	}
	if configID != 0 {
		var config models.UserEmailSyncConfig
		if err := database.DB.Where("id = ?", configID).First(&config).Error; err != nil {
			return UserEmailSyncResult{}, err
		}
		configs = []models.UserEmailSyncConfig{config}
	}
	total := UserEmailSyncResult{}
	for _, config := range configs {
		result, err := syncUserEmailConfigNow(ctx, config, username)
		total.TotalCount += result.TotalCount
		total.CreatedCount += result.CreatedCount
		total.UpdatedCount += result.UpdatedCount
		total.DisabledCount += result.DisabledCount
		if err == nil && result.TotalCount > 0 {
			total.Message = fmt.Sprintf("username=%s total=%d created=%d updated=%d", username, total.TotalCount, total.CreatedCount, total.UpdatedCount)
			return total, nil
		}
		if err != nil && configID != 0 {
			return total, err
		}
	}
	if total.TotalCount == 0 {
		return total, fmt.Errorf("user email not found from external sync: %s", username)
	}
	return total, nil
}

func syncUserEmailConfigNow(ctx context.Context, config models.UserEmailSyncConfig, username string) (UserEmailSyncResult, error) {
	run := models.UserEmailSyncRun{
		ConfigKey: config.Key,
		Status:    "running",
		StartedAt: time.Now(),
	}
	if err := database.DB.Create(&run).Error; err != nil {
		return UserEmailSyncResult{}, err
	}
	result, syncErr := syncUserEmailMappings(ctx, config, username)
	finishedAt := time.Now()
	updates := map[string]any{
		"status":         "success",
		"total_count":    result.TotalCount,
		"created_count":  result.CreatedCount,
		"updated_count":  result.UpdatedCount,
		"disabled_count": result.DisabledCount,
		"finished_at":    &finishedAt,
	}
	if syncErr != nil {
		updates["status"] = "failed"
		updates["error_message"] = syncErr.Error()
	}
	_ = database.DB.Model(&models.UserEmailSyncRun{}).Where("id = ?", run.ID).Updates(updates).Error
	if syncErr != nil {
		return result, syncErr
	}
	result.Message = fmt.Sprintf("total=%d created=%d updated=%d disabled=%d", result.TotalCount, result.CreatedCount, result.UpdatedCount, result.DisabledCount)
	return result, nil
}

func syncUserEmailMappings(ctx context.Context, config models.UserEmailSyncConfig, username string) (UserEmailSyncResult, error) {
	if !config.Enabled {
		return UserEmailSyncResult{}, fmt.Errorf("user email sync config is disabled")
	}
	if strings.TrimSpace(config.URL) == "" {
		return UserEmailSyncResult{}, fmt.Errorf("user email sync url is required")
	}
	timeout := time.Duration(config.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	method := strings.ToUpper(strings.TrimSpace(config.Method))
	if method == "" {
		method = http.MethodGet
	}
	url := config.URL
	var reqBody io.Reader
	if username != "" && strings.TrimSpace(config.UserQueryParam) != "" {
		reqURL, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return UserEmailSyncResult{}, err
		}
		query := reqURL.URL.Query()
		query.Set(strings.TrimSpace(config.UserQueryParam), username)
		reqURL.URL.RawQuery = query.Encode()
		url = reqURL.URL.String()
	}
	if method == http.MethodPost {
		bodyText := config.RequestBody
		if username != "" {
			bodyText = strings.ReplaceAll(bodyText, "{{username}}", username)
		}
		reqBody = bytes.NewBufferString(bodyText)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, url, reqBody)
	if err != nil {
		return UserEmailSyncResult{}, err
	}
	for key, value := range ensureJSONB(config.Headers) {
		header := strings.TrimSpace(key)
		if header == "" {
			continue
		}
		req.Header.Set(header, strings.TrimSpace(fmt.Sprint(value)))
	}
	if method == http.MethodPost && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return UserEmailSyncResult{}, err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 20*1024*1024))
	if err != nil {
		return UserEmailSyncResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return UserEmailSyncResult{}, fmt.Errorf("user email sync http status %d: %s", resp.StatusCode, truncateNotificationText(string(respBody), 512))
	}
	records, err := parseUserEmailSyncRecords(respBody, config, username)
	if err != nil {
		return UserEmailSyncResult{}, err
	}
	if username != "" {
		filtered := records[:0]
		for _, record := range records {
			if strings.EqualFold(record.Username, username) {
				filtered = append(filtered, record)
			}
		}
		records = filtered
	}
	return upsertUserEmailSyncRecords(records, config)
}

type userEmailSyncRecord struct {
	Username string
	Email    string
}

func parseUserEmailSyncRecords(body []byte, config models.UserEmailSyncConfig, requestedUsername string) ([]userEmailSyncRecord, error) {
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	itemsRaw := jsonPathValue(payload, config.ItemsPath)
	if itemsRaw == nil {
		itemsRaw = payload
	}
	items, ok := itemsRaw.([]any)
	if !ok {
		if _, objectOK := itemsRaw.(map[string]any); !objectOK || strings.TrimSpace(requestedUsername) == "" {
			return nil, fmt.Errorf("items_path does not resolve to an array or single-user object")
		}
		items = []any{itemsRaw}
	}
	usernamePath := defaultString(strings.TrimSpace(config.UsernamePath), "username")
	emailPath := defaultString(strings.TrimSpace(config.EmailPath), "email")
	records := make([]userEmailSyncRecord, 0, len(items))
	for _, item := range items {
		username := strings.TrimSpace(fmt.Sprint(jsonPathValue(item, usernamePath)))
		if (username == "" || username == "<nil>") && strings.TrimSpace(requestedUsername) != "" {
			username = strings.TrimSpace(requestedUsername)
		}
		email := strings.TrimSpace(fmt.Sprint(jsonPathValue(item, emailPath)))
		if username == "" || username == "<nil>" || email == "" || email == "<nil>" {
			continue
		}
		records = append(records, userEmailSyncRecord{Username: username, Email: email})
	}
	return records, nil
}

func upsertUserEmailSyncRecords(records []userEmailSyncRecord, config models.UserEmailSyncConfig) (UserEmailSyncResult, error) {
	result := UserEmailSyncResult{TotalCount: len(records)}
	seen := map[string]struct{}{}
	now := time.Now()
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		for _, record := range records {
			key := strings.ToLower(strings.TrimSpace(record.Username))
			if key == "" {
				continue
			}
			seen[key] = struct{}{}
			var existing models.UserEmailMapping
			err := tx.Where("LOWER(username) = LOWER(?)", record.Username).First(&existing).Error
			if err != nil && err != gorm.ErrRecordNotFound {
				return err
			}
			if err == gorm.ErrRecordNotFound {
				item := models.UserEmailMapping{
					Username:     record.Username,
					Email:        record.Email,
					Source:       "external_api",
					LastSyncedAt: &now,
					Enabled:      true,
				}
				if err := tx.Create(&item).Error; err != nil {
					return err
				}
				result.CreatedCount++
				continue
			}
			updates := map[string]any{
				"email":          record.Email,
				"source":         "external_api",
				"last_synced_at": &now,
				"enabled":        true,
			}
			if err := tx.Model(&existing).Updates(updates).Error; err != nil {
				return err
			}
			result.UpdatedCount++
		}
		if config.DisableMissing {
			var existing []models.UserEmailMapping
			if err := tx.Where("source = ? AND enabled = ?", "external_api", true).Find(&existing).Error; err != nil {
				return err
			}
			for _, item := range existing {
				if _, ok := seen[strings.ToLower(item.Username)]; ok {
					continue
				}
				if err := tx.Model(&item).Update("enabled", false).Error; err != nil {
					return err
				}
				result.DisabledCount++
			}
		}
		return nil
	})
	return result, err
}

func defaultUserEmailSyncConfig() (models.UserEmailSyncConfig, error) {
	var config models.UserEmailSyncConfig
	err := database.DB.Where("key = ?", "default").First(&config).Error
	if err == nil {
		return config, nil
	}
	if err != gorm.ErrRecordNotFound {
		return models.UserEmailSyncConfig{}, err
	}
	config = models.UserEmailSyncConfig{
		Key:            "default",
		Name:           "默认用户邮箱同步",
		Enabled:        false,
		Method:         "GET",
		Headers:        models.JSONB{},
		UserQueryParam: "username",
		TimeoutSeconds: 10,
		ItemsPath:      "data.items",
		UsernamePath:   "username",
		EmailPath:      "email",
	}
	return config, database.DB.Create(&config).Error
}

func userEmailSyncConfigFromRequest(existing models.UserEmailSyncConfig, req UserEmailSyncConfigRequest) (models.UserEmailSyncConfig, error) {
	existing.Name = defaultString(strings.TrimSpace(req.Name), "默认用户邮箱同步")
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.URL = strings.TrimSpace(req.URL)
	existing.Method = defaultString(strings.ToUpper(strings.TrimSpace(req.Method)), "GET")
	if existing.Method != http.MethodGet && existing.Method != http.MethodPost {
		return models.UserEmailSyncConfig{}, fmt.Errorf("only GET and POST methods are supported")
	}
	existing.Headers = ensureJSONB(req.Headers)
	existing.RequestBody = strings.TrimSpace(req.RequestBody)
	existing.UserQueryParam = strings.TrimSpace(req.UserQueryParam)
	existing.TimeoutSeconds = req.TimeoutSeconds
	if existing.TimeoutSeconds <= 0 {
		existing.TimeoutSeconds = 10
	}
	existing.ItemsPath = defaultString(strings.TrimSpace(req.ItemsPath), "data.items")
	existing.UsernamePath = defaultString(strings.TrimSpace(req.UsernamePath), "username")
	existing.EmailPath = defaultString(strings.TrimSpace(req.EmailPath), "email")
	existing.DisableMissing = req.DisableMissing
	return existing, nil
}

func enabledUserEmailSyncConfigs() ([]models.UserEmailSyncConfig, error) {
	var configs []models.UserEmailSyncConfig
	if err := database.DB.Where("enabled = ?", true).Order("key ASC").Find(&configs).Error; err != nil {
		return nil, err
	}
	return configs, nil
}

func userEmailSyncConfigForResponse(config models.UserEmailSyncConfig, includeSensitive bool) models.UserEmailSyncConfig {
	if includeSensitive {
		return config
	}
	config.Headers = maskSensitiveConfig(ensureJSONB(config.Headers))
	return config
}

func jsonPathValue(value any, path string) any {
	path = strings.TrimSpace(path)
	if path == "" {
		return value
	}
	current := value
	for _, part := range strings.Split(path, ".") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		object, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current = object[part]
	}
	return current
}
