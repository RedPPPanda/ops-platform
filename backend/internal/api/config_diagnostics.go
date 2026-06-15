package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

func GetConfigDiagnostics(c *gin.Context) {
	builder := &configDiagnosticsBuilder{}
	syncConfigDiagnosticProjections(builder)
	validateConfigModuleDependencies(builder)
	ctx := newConfigDiagnosticsContext(builder)
	runConfigDiagnosticsModules(ctx)

	status := "ok"
	if len(builder.errors) > 0 {
		status = "error"
	} else if len(builder.warnings) > 0 {
		status = "warning"
	}

	c.JSON(http.StatusOK, ConfigDiagnosticsResponse{
		Status:      status,
		GeneratedAt: time.Now(),
		Counts:      ctx.counts(),
		Projections: configProjectionStatuses(),
		Summaries:   configDiagnosticSummaries(builder.errors, builder.warnings),
		Errors:      configDiagnosticItemsOrEmpty(builder.errors),
		Warnings:    configDiagnosticItemsOrEmpty(builder.warnings),
	})
}

func configDiagnosticItemsOrEmpty(items []ConfigDiagnosticItem) []ConfigDiagnosticItem {
	if items == nil {
		return []ConfigDiagnosticItem{}
	}
	return items
}
