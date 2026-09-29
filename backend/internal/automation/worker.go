package automation

import (
	"context"
	"log"
	"time"
)

func StartWorker(ctx context.Context, executor *Executor) {
	resume := func() {
		count, err := executor.ResumeDue(100)
		if err != nil {
			log.Printf("automation worker resume failed: %v", err)
			return
		}
		if count > 0 {
			log.Printf("automation worker resumed %d run(s)", count)
		}
	}
	trigger := func() {
		count, err := executor.TriggerJobHealthEvents(200)
		if err != nil {
			log.Printf("automation worker job health trigger failed: %v", err)
			return
		}
		if count > 0 {
			log.Printf("automation worker started %d job health run(s)", count)
		}
	}
	flush := func() {
		count, err := executor.FlushNotificationBatches(100)
		if err != nil {
			log.Printf("automation worker notification digest failed: %v", err)
			return
		}
		if count > 0 {
			log.Printf("automation worker sent %d notification digest(s)", count)
		}
	}
	resume()
	trigger()
	flush()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			resume()
			trigger()
			flush()
		}
	}
}
