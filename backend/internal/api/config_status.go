package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type configStatusResponse struct {
	Source     string `json:"source"`
	Configured bool   `json:"configured"`
	Directory  string `json:"directory,omitempty"`
	FileCount  int    `json:"file_count"`
	Message    string `json:"message,omitempty"`
}

func configStatusForDir(kind string, resolveDir func() (string, error)) configStatusResponse {
	status := configStatusResponse{Source: "config_file"}
	dir, err := resolveDir()
	if err != nil {
		status.Message = fmt.Sprintf("resolve %s config directory failed: %v", kind, err)
		return status
	}
	status.Directory = dir

	count, exists, err := countJSONConfigFiles(dir)
	status.FileCount = count
	if err != nil {
		status.Message = fmt.Sprintf("read %s config directory failed: %v", kind, err)
		return status
	}
	if !exists {
		status.Message = fmt.Sprintf("%s config directory does not exist", kind)
		return status
	}
	if count == 0 {
		status.Message = fmt.Sprintf("%s config directory has no json files", kind)
		return status
	}

	status.Configured = true
	return status
}

func countJSONConfigFiles(dir string) (int, bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, false, nil
		}
		return 0, false, err
	}

	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if filepath.Ext(name) == ".json" {
			count++
		}
	}
	return count, true, nil
}
