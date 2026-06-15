package api

import (
	"sync"
	"time"
)

type ConfigProjectionStatus struct {
	Key           string     `json:"key"`
	Title         string     `json:"title"`
	Directory     string     `json:"directory"`
	Status        string     `json:"status"`
	LastAttemptAt *time.Time `json:"last_attempt_at,omitempty"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
	Items         int64      `json:"items"`
	SyncCount     int64      `json:"sync_count"`
	FailCount     int64      `json:"fail_count"`
}

type ConfigProjectionSyncRequest struct {
	Scope string `json:"scope"`
}

type ConfigModuleMetadata struct {
	Key           string   `json:"key"`
	Title         string   `json:"title"`
	Directory     string   `json:"directory"`
	Visible       bool     `json:"visible"`
	CanSync       bool     `json:"can_sync"`
	CanDiagnose   bool     `json:"can_diagnose"`
	SyncScope     string   `json:"sync_scope"`
	DiagnosticKey string   `json:"diagnostic_key"`
	Children      []string `json:"children,omitempty"`
	Dependencies  []string `json:"dependencies,omitempty"`
}

type configProjectionStatusEntry struct {
	Key           string
	Title         string
	Directory     string
	LastAttemptAt *time.Time
	LastSuccessAt *time.Time
	LastError     string
}

type configProjectionProjector struct {
	Key           string
	Title         string
	Directory     string
	Visible       bool
	SyncScope     string
	DiagnosticKey string
	Children      []string
	Dependencies  []string
	Sync          func(force bool) error
	Count         func() int64
	Diagnose      func(*configDiagnosticsContext)
}

var configProjectionStatusMu sync.Mutex
var configProjectionStatusEntries = map[string]configProjectionStatusEntry{}
var configProjectionRegistry = map[string]configProjectionProjector{}
var configProjectionVisibleOrder []string
var configProjectionSyncAllOrder []string
var configProjectionDiagnosticOrder []string
