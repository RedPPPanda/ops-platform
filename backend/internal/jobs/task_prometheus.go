package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"ops-platform/backend/internal/models"
)

func queryPrometheus(ctx context.Context, dataSource models.DataSource, query string) (prometheusQueryResponse, error) {
	var decoded prometheusQueryResponse
	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := dataSource.URL + "/api/v1/query?query=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decoded, err
	}
	switch dataSource.AuthType {
	case "basic":
		req.SetBasicAuth(dataSource.Username, dataSource.Password)
	case "bearer":
		if dataSource.Token != "" {
			req.Header.Set("Authorization", "Bearer "+dataSource.Token)
		}
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return decoded, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return decoded, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return decoded, err
	}
	if decoded.Status != "success" {
		if decoded.Error != "" {
			return decoded, errors.New(decoded.Error)
		}
		return decoded, fmt.Errorf("prometheus query failed")
	}
	return decoded, nil
}
