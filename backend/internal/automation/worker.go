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
	resume()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			resume()
		}
	}
}
