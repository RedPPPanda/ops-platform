package api

import "time"

type ConfigDiagnosticItem struct {
	Level      string         `json:"level"`
	Module     string         `json:"module,omitempty"`
	Category   string         `json:"category"`
	Code       string         `json:"code"`
	Scope      string         `json:"scope"`
	Key        string         `json:"key"`
	Path       string         `json:"path,omitempty"`
	Message    string         `json:"message"`
	Suggestion string         `json:"suggestion,omitempty"`
	Detail     map[string]any `json:"detail,omitempty"`
}

type ConfigDiagnosticSummary struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	Errors   int    `json:"errors"`
	Warnings int    `json:"warnings"`
}

type ConfigDiagnosticsResponse struct {
	Status      string                    `json:"status"`
	GeneratedAt time.Time                 `json:"generated_at"`
	Counts      map[string]int            `json:"counts"`
	Projections []ConfigProjectionStatus  `json:"projections"`
	Summaries   []ConfigDiagnosticSummary `json:"summaries"`
	Errors      []ConfigDiagnosticItem    `json:"errors"`
	Warnings    []ConfigDiagnosticItem    `json:"warnings"`
}

type configDiagnosticsBuilder struct {
	errors   []ConfigDiagnosticItem
	warnings []ConfigDiagnosticItem
}
