package automation

import (
	"encoding/base64"
	"fmt"
	"html"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

// JobHealthNotificationItem is the reusable, provider-independent content
// model for the former job-health workflow. It keeps the existing user-facing
// message semantics while allowing another extension runtime to own grouping
// and delivery.
type JobHealthNotificationItem struct {
	FindingKey       string
	RuleKey          string
	User             string
	ClusterCode      string
	ClusterName      string
	JobID            string
	JobName          string
	Partition        string
	Workdir          string
	NoticeTitle      string
	NoticeSummary    string
	NoticeReason     string
	ResourceUsage    string
	ChartBase64      string
	ChartWindowLabel string
	ObservedAt       time.Time
}

// BuildJobHealthNotificationItem reuses the established job-health notice and
// resource-summary semantics. Chart rendering is best-effort because the
// notification remains valid when there are too few samples for a curve.
func BuildJobHealthNotificationItem(db *gorm.DB, job models.JobCurrent, ruleKey string, observedAt, now time.Time, findingKey string) (JobHealthNotificationItem, error) {
	if db == nil {
		return JobHealthNotificationItem{}, fmt.Errorf("job health notification database is required")
	}
	if observedAt.IsZero() {
		observedAt = now
	}
	if now.IsZero() {
		now = time.Now()
	}
	noticeHealth := "idle"
	if strings.Contains(strings.ToLower(strings.TrimSpace(ruleKey)), "overloaded") {
		noticeHealth = "overloaded"
	}
	noticeJob := job
	noticeJob.Health = noticeHealth
	title, summary, reason := jobResourceNotice(noticeJob)
	executor := &Executor{repository: &Repository{db: db}, now: func() time.Time { return now }}
	resourceUsage, err := executor.jobResourceUsageSummary(job, noticeHealth, observedAt)
	if err != nil {
		return JobHealthNotificationItem{}, err
	}
	item := JobHealthNotificationItem{
		FindingKey:    findingKey,
		RuleKey:       ruleKey,
		User:          strings.TrimSpace(job.User),
		ClusterCode:   strings.TrimSpace(job.Cluster.Code),
		ClusterName:   strings.TrimSpace(job.Cluster.Name),
		JobID:         strings.TrimSpace(job.JobID),
		JobName:       strings.TrimSpace(job.JobName),
		Partition:     strings.TrimSpace(job.Partition),
		Workdir:       jobWorkdir(job),
		NoticeTitle:   title,
		NoticeSummary: summary,
		NoticeReason:  reason,
		ResourceUsage: resourceUsage,
		ObservedAt:    observedAt,
	}
	window := 6 * time.Hour
	item.ChartWindowLabel = "最近 6 小时"
	if noticeHealth == "overloaded" {
		window = 30 * time.Minute
		item.ChartWindowLabel = "连续 30 分钟"
	}
	var samples []models.JobHistorySample
	if err := db.Where("cluster_id = ? AND job_id = ? AND observed_at > ? AND observed_at <= ?", job.ClusterID, job.JobID, observedAt.Add(-window), observedAt).
		Order("observed_at ASC").Find(&samples).Error; err != nil {
		return JobHealthNotificationItem{}, err
	}
	if len(samples) >= 2 {
		chart, chartErr := renderCPUChartPNG(samples)
		if chartErr != nil {
			return JobHealthNotificationItem{}, chartErr
		}
		item.ChartBase64 = base64.StdEncoding.EncodeToString(chart)
	}
	return item, nil
}

// BuildJobHealthNotification renders one logical notification for a user and
// returns inline images with stable per-item content IDs. It is deliberately
// independent from a workflow definition and can be reused by built-in or
// external providers.
func BuildJobHealthNotification(items []JobHealthNotificationItem, subject, contentType string) (string, string, []InlineImage) {
	if strings.TrimSpace(subject) == "" {
		subject = "作业资源使用提醒"
	}
	isHTML := strings.Contains(strings.ToLower(contentType), "text/html")
	if len(items) > 1 {
		subject = fmt.Sprintf("%s（%d 个任务）", subject, len(items))
	}
	if !isHTML {
		parts := make([]string, 0, len(items))
		for index, item := range items {
			parts = append(parts, fmt.Sprintf("[%d] %s\n%s\n资源使用情况：\n%s\n集群：%s\n作业编号：%s\n作业名称：%s\n分区：%s\n工作路径：%s\n首次/最近检测：%s",
				index+1,
				item.NoticeTitle,
				item.NoticeSummary,
				item.ResourceUsage,
				defaultJobHealthText(item.ClusterName, item.ClusterCode),
				defaultJobHealthText(item.JobID, "-"),
				defaultJobHealthText(item.JobName, "-"),
				defaultJobHealthText(item.Partition, "-"),
				defaultJobHealthText(item.Workdir, "暂无数据"),
				item.ObservedAt.Format("2006-01-02 15:04:05")))
		}
		return subject, "您好，以下作业需要您关注：\n\n" + strings.Join(parts, "\n\n") + "\n\n请检查作业是否仍按预期运行。本邮件由系统自动发送，无需回复。", nil
	}

	images := make([]InlineImage, 0, len(items))
	sections := make([]string, 0, len(items))
	for index, item := range items {
		chart := ""
		if item.ChartBase64 != "" {
			cid := fmt.Sprintf("job-health-chart-%d", index+1)
			chart = fmt.Sprintf(`<div style="margin:16px 0"><div style="font-weight:600">%s CPU 使用曲线</div><div style="font-size:13px;color:#64748b;margin:4px 0 8px"><span style="color:#2563eb">●</span> 实际使用　<span style="color:#ef4444">●</span> 申请量</div><img src="cid:%s" alt="CPU 资源使用曲线" style="display:block;max-width:100%%;height:auto;border:1px solid #e2e8f0;border-radius:6px"></div>`, html.EscapeString(item.ChartWindowLabel), cid)
			images = append(images, InlineImage{ContentID: cid, Filename: fmt.Sprintf("job-resource-usage-%d.png", index+1), MimeType: "image/png", Data: item.ChartBase64})
		}
		sections = append(sections, fmt.Sprintf(`<section style="margin:0 0 24px"><h3 style="margin-bottom:8px">%s</h3><p>%s</p><h4 style="margin-bottom:8px">资源使用情况</h4><pre style="font-family:inherit;background:#f8fafc;padding:12px;border-radius:6px;white-space:pre-wrap">%s</pre>%s<h4 style="margin-bottom:8px">作业信息</h4><div>集群：%s<br>作业编号：%s<br>作业名称：%s<br>分区：%s<br>工作路径：%s</div><p>请及时登录集群检查该作业是否异常。可使用以下命令查询当前队列及历史账务记录：</p><pre style="background:#f1f5f9;padding:10px;border-radius:6px">squeue -j %s\nsacct -j %s --format=JobID,JobName,State,Elapsed,AllocCPUS,NodeList</pre><p style="color:#64748b">%s</p></section>`,
			html.EscapeString(item.NoticeTitle), html.EscapeString(item.NoticeSummary), html.EscapeString(item.ResourceUsage), chart,
			html.EscapeString(defaultJobHealthText(item.ClusterName, item.ClusterCode)), html.EscapeString(defaultJobHealthText(item.JobID, "-")), html.EscapeString(defaultJobHealthText(item.JobName, "-")), html.EscapeString(defaultJobHealthText(item.Partition, "-")), html.EscapeString(defaultJobHealthText(item.Workdir, "暂无数据")), html.EscapeString(item.JobID), html.EscapeString(item.JobID), html.EscapeString(item.NoticeReason)))
	}
	content := `<div style="font-family:Arial,'Microsoft YaHei',sans-serif;color:#1f2937;line-height:1.7;max-width:900px"><p>您好，以下作业需要您关注：</p>` + strings.Join(sections, "") + `<p style="color:#64748b">如果作业仍在正常计算，本邮件仅作为资源使用提醒。此邮件由系统自动发送，无需回复。</p></div>`
	return subject, content, images
}

func defaultJobHealthText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
