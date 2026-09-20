package jobs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func ListTasks(c *gin.Context) {
	items, err := loadScheduledTaskViews()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list scheduled tasks failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ExportTasks(c *gin.Context) {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "export scheduled tasks failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ImportTasks(c *gin.Context) {
	body, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	var payload TaskConfigPackage
	if err := json.Unmarshal(body, &payload); err != nil {
		var items []TaskUpdateRequest
		if err := json.Unmarshal(body, &items); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
			return
		}
		payload.Items = items
	}
	imported, err := importScheduledTaskPackage(payload.Items)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"imported": imported})
}

func ValidateTask(c *gin.Context) {
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, TaskValidationResponse{Valid: false, Error: "invalid request"})
		return
	}
	task, err := taskFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusOK, TaskValidationResponse{Valid: false, Error: err.Error()})
		return
	}
	c.JSON(http.StatusOK, TaskValidationResponse{
		Valid:            true,
		NormalizedConfig: task.Config,
		Task:             taskPackageItem(task),
	})
}

func CreateTask(c *gin.Context) {
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	_, err := mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		for _, item := range items {
			if strings.TrimSpace(item.Key) == strings.TrimSpace(req.Key) {
				return nil, fmt.Errorf("task key already exists")
			}
		}
		task, err := taskFromRequest(req, nil)
		if err != nil {
			return nil, err
		}
		return append(items, taskPackageItem(task)), nil
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create scheduled task failed"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"created": true})
}

func UpdateTask(c *gin.Context) {
	task, ok, err := scheduledTaskViewByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scheduled task failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	var req TaskUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	_, err = mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		next, err := taskFromRequest(req, &task)
		if err != nil {
			return nil, err
		}
		index := -1
		for i, item := range items {
			if item.Key == task.Key {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, fmt.Errorf("scheduled task not found")
		}
		items[index] = taskPackageItem(next)
		return items, nil
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update scheduled task failed"})
		return
	}
	c.JSON(http.StatusOK, task)
}

func DeleteTask(c *gin.Context) {
	task, ok, err := scheduledTaskViewByID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scheduled task failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	if _, running := runningTasks.Load(task.Key); running {
		c.JSON(http.StatusBadRequest, gin.H{"error": "scheduled task is running"})
		return
	}
	_, err = mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		next := make([]TaskUpdateRequest, 0, len(items))
		for _, item := range items {
			if item.Key == task.Key {
				continue
			}
			next = append(next, item)
		}
		return next, nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete scheduled task failed"})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete scheduled task failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func RunTaskNow(c *gin.Context) {
	// Load and reserve under the same config lock used by extension mode
	// changes. This prevents a manual run from starting with the old mode after
	// a cutover request has passed its safety checks.
	scheduledTaskConfigMu.Lock()
	if err := syncScheduledTaskStateFromFile(); err != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "sync scheduled tasks failed"})
		return
	}
	tasks, err := loadScheduledTaskViews()
	if err != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load scheduled task failed"})
		return
	}
	var task ScheduledTaskView
	ok := false
	for _, candidate := range tasks {
		if fmt.Sprint(candidate.ID) == strings.TrimSpace(c.Param("id")) {
			task = candidate
			ok = true
			break
		}
	}
	if !ok {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"error": "scheduled task not found"})
		return
	}
	if !reserveScheduledTask(task.Key) {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusOK, gin.H{"task": task, "status": "error", "error": "task is already running"})
		return
	}
	scheduledTaskConfigMu.Unlock()
	result, err := runReservedTask(c.Request.Context(), task)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"task": task, "status": "error", "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"task": task, "status": "ok", "message": result.Message})
}
