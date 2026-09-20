package runtime

import (
	"context"
	"encoding/json"
	"log"

	"ops-platform/backend/internal/models"
)

type LogEventLogger struct{}

func (LogEventLogger) Event(_ context.Context, code, message string, details models.JSONB) {
	encoded, err := json.Marshal(details)
	if err != nil {
		log.Printf("%s %s", code, message)
		return
	}
	log.Printf("%s %s details=%s", code, message, encoded)
}
