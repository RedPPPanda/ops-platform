package api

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

func checkPrometheus(ctx context.Context, dataSource models.DataSource) (string, string) {
	if dataSource.Type != "prometheus" {
		return "unhealthy", "unsupported data source type"
	}

	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := dataSource.URL + "/api/v1/query?query=up"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "unhealthy", err.Error()
	}
	applyDataSourceAuth(req, dataSource)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "unhealthy", err.Error()
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "unhealthy", fmt.Sprintf("prometheus returned status %d", resp.StatusCode)
	}

	return "healthy", "ok"
}

func queryPrometheus(ctx context.Context, dataSource models.DataSource, query string) (PrometheusQueryResponse, error) {
	return queryPrometheusAt(ctx, dataSource, query, nil)
}

func queryPrometheusAt(ctx context.Context, dataSource models.DataSource, query string, at *time.Time) (PrometheusQueryResponse, error) {
	var decoded PrometheusQueryResponse

	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	values := url.Values{}
	values.Set("query", query)
	if at != nil && !at.IsZero() {
		values.Set("time", at.Format(time.RFC3339Nano))
	}
	endpoint := dataSource.URL + "/api/v1/query?" + values.Encode()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decoded, err
	}
	applyDataSourceAuth(req, dataSource)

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

func queryPrometheusRange(ctx context.Context, dataSource models.DataSource, query string, start string, end string, step string) (PrometheusQueryResponse, error) {
	var decoded PrometheusQueryResponse

	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout < 30*time.Second {
		timeout = 30 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	values := url.Values{}
	values.Set("query", query)
	values.Set("start", start)
	values.Set("end", end)
	values.Set("step", step)

	endpoint := dataSource.URL + "/api/v1/query_range?" + values.Encode()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decoded, err
	}
	applyDataSourceAuth(req, dataSource)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return decoded, fmt.Errorf("prometheus query_range timeout")
		}
		return decoded, fmt.Errorf("prometheus query_range request failed")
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
		return decoded, fmt.Errorf("prometheus query_range failed")
	}

	return decoded, nil
}

func applyDataSourceAuth(req *http.Request, dataSource models.DataSource) {
	switch dataSource.AuthType {
	case "basic":
		req.SetBasicAuth(dataSource.Username, dataSource.Password)
	case "bearer":
		if dataSource.Token != "" {
			req.Header.Set("Authorization", "Bearer "+dataSource.Token)
		}
	}
}
