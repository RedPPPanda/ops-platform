package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func NotificationShadowExtensionKey(extensionKey string) string {
	return strings.TrimSpace(extensionKey) + ".notification-shadow"
}

type NotificationPlanItem struct {
	ClusterID           uint           `json:"cluster_id"`
	GroupKey            string         `json:"group_key"`
	RecipientSet        []RecipientRef `json:"recipient_set,omitempty"`
	TemplateKey         string         `json:"template_key,omitempty"`
	Subject             string         `json:"subject,omitempty"`
	IncludedObjects     []string       `json:"included_objects,omitempty"`
	DedupIdentities     []string       `json:"dedup_identities,omitempty"`
	ShouldNotifyObjects models.JSONB   `json:"should_notify_objects,omitempty"`
	SuppressedObjects   []string       `json:"suppressed_objects,omitempty"`
	SuppressionReason   models.JSONB   `json:"suppression_reason,omitempty"`
}

type NotificationPlanComparison struct {
	GroupKey           string               `json:"group_key"`
	Legacy             NotificationPlanItem `json:"legacy"`
	Shadow             NotificationPlanItem `json:"shadow"`
	Mismatch           bool                 `json:"mismatch"`
	MismatchCategories []string             `json:"mismatch_categories,omitempty"`
	MismatchReasons    []string             `json:"mismatch_reasons,omitempty"`
}

type NotificationShadowResult struct {
	ExtensionKey    string                       `json:"extension_key"`
	RuleKey         string                       `json:"rule_key"`
	ComparisonPhase string                       `json:"comparison_phase"`
	ComparedAt      time.Time                    `json:"compared_at"`
	EvaluationID    string                       `json:"evaluation_id,omitempty"`
	EvaluatedAt     time.Time                    `json:"evaluated_at,omitempty"`
	SnapshotCutoff  time.Time                    `json:"snapshot_cutoff,omitempty"`
	Groups          []NotificationPlanComparison `json:"groups,omitempty"`
	Stats           models.JSONB                 `json:"stats,omitempty"`
}

func (result NotificationShadowResult) Validate() error {
	if strings.TrimSpace(result.ExtensionKey) == "" || strings.TrimSpace(result.RuleKey) == "" {
		return fmt.Errorf("notification shadow extension_key and rule_key are required")
	}
	if result.ComparedAt.IsZero() {
		return fmt.Errorf("notification shadow compared_at is required")
	}
	if result.ComparisonPhase != "" && normalizeShadowComparisonPhase(result.ComparisonPhase) == "" {
		return fmt.Errorf("unsupported notification shadow comparison phase: %s", result.ComparisonPhase)
	}
	seen := map[string]struct{}{}
	for _, group := range result.Groups {
		if strings.TrimSpace(group.GroupKey) == "" || group.Legacy.GroupKey != group.GroupKey || group.Shadow.GroupKey != group.GroupKey {
			return fmt.Errorf("notification shadow group identity is incomplete")
		}
		if _, exists := seen[group.GroupKey]; exists {
			return fmt.Errorf("duplicate notification shadow group: %s", group.GroupKey)
		}
		seen[group.GroupKey] = struct{}{}
	}
	return nil
}

type NotificationShadowEngine struct {
	Providers *ProviderRegistry
}

func NewNotificationShadowEngine(providers *ProviderRegistry) *NotificationShadowEngine {
	return &NotificationShadowEngine{Providers: providers}
}

// Evaluate asks the existing formatter to render two plans, but never calls a
// NotificationSender. The legacy plan receives only findings that the legacy
// state decision would allow through; the shadow plan receives only findings
// that the virtual state decision would allow through.
func (engine *NotificationShadowEngine) Evaluate(ctx context.Context, request EvaluationRequest, condition ShadowEvaluationResult, state StateShadowEvaluationResult) (NotificationShadowResult, error) {
	if engine == nil || engine.Providers == nil {
		return NotificationShadowResult{}, fmt.Errorf("notification shadow provider registry is required")
	}
	if err := request.Validate(); err != nil {
		return NotificationShadowResult{}, err
	}
	if err := condition.Validate(); err != nil {
		return NotificationShadowResult{}, err
	}
	if err := state.Validate(); err != nil {
		return NotificationShadowResult{}, err
	}
	provider, ok := engine.Providers.Get(request.ExtensionKey)
	if !ok {
		return NotificationShadowResult{}, fmt.Errorf("extension provider not found: %s", request.ExtensionKey)
	}
	formatter, ok := provider.(NotificationFormatter)
	if !ok {
		return NotificationShadowResult{}, fmt.Errorf("extension provider does not expose notification formatting: %s", request.ExtensionKey)
	}
	stateByObject := make(map[string]StateShadowObjectComparison, len(state.Objects))
	for _, item := range state.Objects {
		ruleKey := item.RuleKey
		if strings.TrimSpace(ruleKey) == "" {
			ruleKey = state.RuleKey
		}
		stateByObject[shadowRuleObjectKey(ruleKey, item.ObjectIdentity.Key)] = item
	}
	comparisonPhase := normalizedShadowResultPhase(condition.ComparisonPhase)
	if state.ComparisonPhase != "" && normalizedShadowResultPhase(state.ComparisonPhase) != comparisonPhase {
		return NotificationShadowResult{}, fmt.Errorf("notification shadow comparison phase differs from state shadow: condition=%s state=%s", comparisonPhase, state.ComparisonPhase)
	}

	legacyFindings := make([]Finding, 0)
	shadowFindings := make([]Finding, 0)
	legacyFindingObjects := map[string]string{}
	shadowFindingObjects := map[string]string{}
	legacyPlan := newNotificationPlanBuilder()
	shadowPlan := newNotificationPlanBuilder()
	for _, object := range condition.Objects {
		ruleKey := object.RuleKey
		if strings.TrimSpace(ruleKey) == "" {
			ruleKey = condition.RuleKey
		}
		stateObject, exists := stateByObject[shadowRuleObjectKey(ruleKey, object.ObjectIdentity.Key)]
		if !exists {
			return NotificationShadowResult{}, fmt.Errorf("state shadow object is missing for %s", object.ObjectIdentity.Key)
		}
		groupKey, clusterID := notificationGroupKey(object)
		legacyPlan.ensureGroup(groupKey, clusterID)
		shadowPlan.ensureGroup(groupKey, clusterID)
		dedupIdentity, dedupErr := shadowDedupDimensionKey(object.ObjectIdentity, condition.Rule.DedupBy)
		if dedupErr != nil {
			return NotificationShadowResult{}, dedupErr
		}
		legacyPlan.addDedupIdentity(groupKey, dedupIdentity)
		shadowPlan.addDedupIdentity(groupKey, dedupIdentity)
		legacyPlan.setShouldNotify(groupKey, object.ObjectIdentity.Key, stateObject.LegacyShouldNotify)
		shadowPlan.setShouldNotify(groupKey, object.ObjectIdentity.Key, stateObject.ShadowShouldNotify)
		if object.LegacyResult {
			if stateObject.LegacyShouldNotify && object.LegacyFinding != nil {
				legacyFindings = append(legacyFindings, *object.LegacyFinding)
				legacyFindingObjects[object.LegacyFinding.DedupKey] = object.ObjectIdentity.Key
			} else {
				legacyPlan.suppress(groupKey, object.ObjectIdentity.Key, notificationSuppressionReason(stateObject.LegacyShouldNotify, stateObject.TransitionReason, "legacy"))
			}
		}
		if object.RuleResult {
			if stateObject.ShadowShouldNotify {
				finding, err := shadowFindingForNotification(object, stateObject, request.ExtensionKey, ruleKey)
				if err != nil {
					shadowPlan.suppress(groupKey, object.ObjectIdentity.Key, "shadow_template_evidence_unavailable")
				} else {
					shadowFindings = append(shadowFindings, finding)
					shadowFindingObjects[finding.DedupKey] = object.ObjectIdentity.Key
				}
			} else {
				shadowPlan.suppress(groupKey, object.ObjectIdentity.Key, notificationSuppressionReason(stateObject.ShadowShouldNotify, stateObject.TransitionReason, "shadow"))
			}
		}
	}

	if len(legacyFindings) > 0 {
		requests, err := formatter.FormatNotifications(ctx, request, legacyFindings)
		if err != nil {
			return NotificationShadowResult{}, fmt.Errorf("format legacy notification shadow plan: %w", err)
		}
		legacyPlan.mergeRequests(requests, legacyFindingObjects)
	}
	if len(shadowFindings) > 0 {
		requests, err := formatter.FormatNotifications(ctx, request, shadowFindings)
		if err != nil {
			return NotificationShadowResult{}, fmt.Errorf("format rule notification shadow plan: %w", err)
		}
		shadowPlan.mergeRequests(requests, shadowFindingObjects)
	}

	groups := unionNotificationGroups(legacyPlan.items, shadowPlan.items)
	result := NotificationShadowResult{
		ExtensionKey:    request.ExtensionKey,
		RuleKey:         condition.RuleKey,
		ComparisonPhase: comparisonPhase,
		ComparedAt:      request.Now.UTC(),
		EvaluationID:    request.Snapshot.ID,
		EvaluatedAt:     request.Snapshot.EvaluatedAt.UTC(),
		SnapshotCutoff:  request.Snapshot.SnapshotCutoff.UTC(),
		Stats: models.JSONB{
			"groups":     len(groups),
			"mismatches": 0,
		},
	}
	categoryCounts := map[string]int{}
	for _, groupKey := range groups {
		legacyItem := legacyPlan.items[groupKey]
		shadowItem := shadowPlan.items[groupKey]
		if legacyItem == nil {
			legacyItem = emptyNotificationPlan(groupKey)
		}
		if shadowItem == nil {
			shadowItem = emptyNotificationPlan(groupKey)
		}
		comparison := NotificationPlanComparison{
			GroupKey: groupKey,
			Legacy:   *legacyItem,
			Shadow:   *shadowItem,
		}
		if legacyPlan.items[groupKey] == nil || shadowPlan.items[groupKey] == nil {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchGrouping)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "notification_group_missing_on_one_side")
		}
		if !sameStringSet(legacyItem.IncludedObjects, shadowItem.IncludedObjects) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchObjectSet)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "included_objects_diff")
		}
		if !sameStringSet(legacyItem.DedupIdentities, shadowItem.DedupIdentities) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchDedup)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "dedup_identity_diff")
		}
		if !sameJSONB(legacyItem.ShouldNotifyObjects, shadowItem.ShouldNotifyObjects) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchSuppression)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "should_notify_diff")
		}
		if !sameRecipients(legacyItem.RecipientSet, shadowItem.RecipientSet) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchRecipient)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "recipient_set_diff")
		}
		if legacyItem.TemplateKey != shadowItem.TemplateKey || legacyItem.Subject != shadowItem.Subject {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchTemplate)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "template_or_subject_diff")
		}
		if !sameStringSet(legacyItem.SuppressedObjects, shadowItem.SuppressedObjects) || !sameJSONB(legacyItem.SuppressionReason, shadowItem.SuppressionReason) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchSuppression)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "suppressed_objects_diff")
		}
		comparison.Mismatch = len(comparison.MismatchCategories) > 0
		if comparison.Mismatch {
			result.Stats["mismatches"] = result.Stats["mismatches"].(int) + 1
			for _, category := range comparison.MismatchCategories {
				categoryCounts[category]++
			}
		}
		result.Groups = append(result.Groups, comparison)
	}
	if len(categoryCounts) > 0 {
		result.Stats["mismatch_categories"] = categoryCounts
	}
	if err := result.Validate(); err != nil {
		return NotificationShadowResult{}, err
	}
	return result, nil
}

func emptyNotificationPlan(groupKey string) *NotificationPlanItem {
	return &NotificationPlanItem{GroupKey: groupKey, ShouldNotifyObjects: models.JSONB{}, SuppressionReason: models.JSONB{}}
}

type notificationPlanBuilder struct {
	items map[string]*NotificationPlanItem
}

func newNotificationPlanBuilder() *notificationPlanBuilder {
	return &notificationPlanBuilder{items: map[string]*NotificationPlanItem{}}
}

func (builder *notificationPlanBuilder) ensureGroup(groupKey string, clusterID uint) *NotificationPlanItem {
	item := builder.items[groupKey]
	if item == nil {
		item = &NotificationPlanItem{GroupKey: groupKey, ClusterID: clusterID, ShouldNotifyObjects: models.JSONB{}, SuppressionReason: models.JSONB{}}
		builder.items[groupKey] = item
	}
	if item.ClusterID == 0 {
		item.ClusterID = clusterID
	}
	return item
}

func (builder *notificationPlanBuilder) setShouldNotify(groupKey, objectKey string, shouldNotify bool) {
	item := builder.ensureGroup(groupKey, 0)
	if item.ShouldNotifyObjects == nil {
		item.ShouldNotifyObjects = models.JSONB{}
	}
	item.ShouldNotifyObjects[objectKey] = shouldNotify
}

func (builder *notificationPlanBuilder) addDedupIdentity(groupKey, dedupIdentity string) {
	item := builder.ensureGroup(groupKey, 0)
	item.DedupIdentities = appendUniqueString(item.DedupIdentities, dedupIdentity)
}

func (builder *notificationPlanBuilder) suppress(groupKey, objectKey, reason string) {
	item := builder.ensureGroup(groupKey, 0)
	item.SuppressedObjects = appendUniqueString(item.SuppressedObjects, objectKey)
	if item.SuppressionReason == nil {
		item.SuppressionReason = models.JSONB{}
	}
	item.SuppressionReason[objectKey] = reason
}

func (builder *notificationPlanBuilder) mergeRequests(requests []NotificationRequest, objectByFinding map[string]string) {
	for _, request := range requests {
		item := builder.ensureGroup(request.GroupKey, notificationRequestClusterID(request))
		item.RecipientSet = mergeRecipients(item.RecipientSet, request.Recipients)
		if item.TemplateKey == "" {
			item.TemplateKey = notificationTemplateKey(request)
		}
		if item.Subject == "" {
			item.Subject = request.Subject
		}
		for _, findingKey := range request.FindingKeys {
			objectKey := objectByFinding[findingKey]
			if objectKey == "" {
				objectKey = findingKey
			}
			item.IncludedObjects = appendUniqueString(item.IncludedObjects, objectKey)
		}
	}
	for _, item := range builder.items {
		sort.Strings(item.IncludedObjects)
		sort.Strings(item.DedupIdentities)
		sort.Strings(item.SuppressedObjects)
		sort.Slice(item.RecipientSet, func(i, j int) bool {
			left := recipientKey(item.RecipientSet[i])
			right := recipientKey(item.RecipientSet[j])
			return left < right
		})
	}
}

func unionNotificationGroups(left, right map[string]*NotificationPlanItem) []string {
	seen := map[string]struct{}{}
	for key := range left {
		seen[key] = struct{}{}
	}
	for key := range right {
		seen[key] = struct{}{}
	}
	result := make([]string, 0, len(seen))
	for key := range seen {
		result = append(result, key)
	}
	sort.Strings(result)
	return result
}

func notificationGroupKey(object ShadowObjectComparison) (string, uint) {
	clusterID, _ := shadowClusterID(object.ObjectIdentity.Fields["cluster_id"])
	user := ""
	if object.LegacyFinding != nil {
		clusterID = object.LegacyFinding.Identity.ClusterID
		user = strings.TrimSpace(object.LegacyFinding.Identity.SubjectKey)
	}
	if user == "" {
		user = strings.TrimSpace(fmt.Sprint(object.ObjectIdentity.Fields["user"]))
	}
	if user == "" || user == "<nil>" {
		user = strings.TrimSpace(fmt.Sprint(object.ObjectIdentity.Fields["object_name"]))
	}
	return fmt.Sprintf("%d:%s", clusterID, user), clusterID
}

func notificationSuppressionReason(shouldNotify bool, transitionReason, _ string) string {
	if shouldNotify {
		return ""
	}
	if strings.Contains(transitionReason, "cooldown") {
		return "cooldown"
	}
	if strings.Contains(transitionReason, "rearm") || strings.Contains(transitionReason, "awaiting_rearm") {
		return "awaiting_rearm"
	}
	return "state_suppressed"
}

func notificationRequestClusterID(request NotificationRequest) uint {
	if request.Metadata == nil {
		return 0
	}
	clusterID, _ := shadowClusterID(request.Metadata["cluster_id"])
	return clusterID
}

func notificationTemplateKey(request NotificationRequest) string {
	if request.Metadata == nil {
		return ""
	}
	value := strings.TrimSpace(fmt.Sprint(request.Metadata["template_key"]))
	if value == "<nil>" {
		return ""
	}
	return value
}

func mergeRecipients(existing, additions []RecipientRef) []RecipientRef {
	seen := map[string]struct{}{}
	result := append([]RecipientRef(nil), existing...)
	for _, recipient := range result {
		seen[recipientKey(recipient)] = struct{}{}
	}
	for _, recipient := range additions {
		key := recipientKey(recipient)
		if key == ":" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, recipient)
	}
	return result
}

func recipientKey(recipient RecipientRef) string {
	return strings.TrimSpace(recipient.Type) + ":" + strings.TrimSpace(recipient.Key)
}

func sameRecipients(left, right []RecipientRef) bool {
	leftKeys := make([]string, 0, len(left))
	rightKeys := make([]string, 0, len(right))
	for _, item := range left {
		leftKeys = append(leftKeys, recipientKey(item))
	}
	for _, item := range right {
		rightKeys = append(rightKeys, recipientKey(item))
	}
	return sameStringSet(leftKeys, rightKeys)
}

func sameStringSet(left, right []string) bool {
	leftCopy := append([]string(nil), left...)
	rightCopy := append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	if len(leftCopy) != len(rightCopy) {
		return false
	}
	for index := range leftCopy {
		if leftCopy[index] != rightCopy[index] {
			return false
		}
	}
	return true
}

func sameJSONB(left, right models.JSONB) bool {
	leftJSON, _ := json.Marshal(left)
	rightJSON, _ := json.Marshal(right)
	return string(leftJSON) == string(rightJSON)
}

func appendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func shadowFindingForNotification(object ShadowObjectComparison, state StateShadowObjectComparison, extensionKey, ruleKey string) (Finding, error) {
	clusterID, err := shadowClusterID(object.ObjectIdentity.Fields["cluster_id"])
	if err != nil {
		return Finding{}, err
	}
	user := strings.TrimSpace(fmt.Sprint(object.ObjectIdentity.Fields["user"]))
	if user == "" || user == "<nil>" {
		user = strings.TrimSpace(fmt.Sprint(object.ObjectIdentity.Fields["object_name"]))
	}
	if object.LegacyFinding != nil && strings.TrimSpace(object.LegacyFinding.Identity.SubjectKey) != "" {
		user = strings.TrimSpace(object.LegacyFinding.Identity.SubjectKey)
	}
	displayID := strings.TrimSpace(fmt.Sprint(object.ObjectIdentity.Fields["job_id"]))
	if displayID == "" || displayID == "<nil>" {
		displayID = user
	}
	evidence := copyJSONB(object.LegacyEvidence)
	if evidence == nil {
		evidence = models.JSONB{}
	}
	for key, value := range object.ObjectIdentity.Fields {
		if _, exists := evidence[key]; !exists {
			evidence[key] = value
		}
	}
	// `slurm_job` is shared by multiple extensions. Only an Observation set
	// that actually exposes the OOM node-risk evidence needs the OOM-specific
	// risk_nodes formatter input; Job Health findings use their own legacy
	// evidence and must not be rejected merely because they have no risk nodes.
	if object.ObjectType == "slurm_job" && shadowHasOOMRiskEvidence(object.RuleObservations) {
		if err := addShadowRiskNodes(evidence, object.RuleObservations); err != nil {
			return Finding{}, err
		}
	}
	if user == "" || displayID == "" {
		return Finding{}, fmt.Errorf("shadow notification object %s has no logical user or display id", object.ObjectIdentity.Key)
	}
	notify := true
	return Finding{
		ExtensionKey: extensionKey,
		RuleKey:      ruleKey,
		Identity:     FindingIdentity{ClusterID: clusterID, ObjectType: object.ObjectType, ObjectKey: object.ObjectIdentity.Key, SubjectType: "user", SubjectKey: user},
		DisplayID:    displayID, State: state.ShadowNextState, Notify: &notify, Severity: "warning",
		DedupKey: "shadow:" + object.ObjectIdentity.Key, ObservedAt: object.ComparedAt, Evidence: evidence,
		Message: "shadow notification plan",
	}, nil
}

func shadowHasOOMRiskEvidence(observations []Observation) bool {
	for _, observation := range observations {
		switch observation.MetricKey {
		case "oom_node_forecast_exceeds_available", "memory_predicted_growth_bytes", "memory_predicted_bytes":
			return true
		}
	}
	return false
}

func addShadowRiskNodes(evidence models.JSONB, observations []Observation) error {
	nodes := map[string]models.JSONB{}
	for _, observation := range observations {
		node := strings.TrimSpace(fmt.Sprint(observation.Dimensions["node"]))
		if node == "" || node == "<nil>" {
			continue
		}
		item := nodes[node]
		if item == nil {
			item = models.JSONB{"node": node}
			nodes[node] = item
		}
		switch observation.MetricKey {
		case "memory_predicted_growth_bytes":
			item["predicted_growth_bytes"] = observation.Value
		case "memory_current_bytes":
			item["current_memory_bytes"] = observation.Value
		case "node_memory_usage_percent":
			if value, ok := observationNumber(observation.Value); ok {
				item["node_memory_usage_ratio"] = value / 100
			}
		case "node_memory_available_bytes":
			item["node_memory_available_bytes"] = observation.Value
		}
	}
	if len(nodes) == 0 {
		if _, exists := evidence["risk_nodes"]; !exists {
			return fmt.Errorf("shadow Slurm notification has no risk nodes")
		}
		return nil
	}
	keys := make([]string, 0, len(nodes))
	for key := range nodes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	riskNodes := make([]any, 0, len(keys))
	for _, key := range keys {
		riskNodes = append(riskNodes, nodes[key])
	}
	evidence["risk_nodes"] = riskNodes
	return nil
}

func observationNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func copyJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return nil
	}
	result := models.JSONB{}
	for key, item := range value {
		result[key] = item
	}
	return result
}

// PersistNotificationShadowResult stores plans by logical group. It only uses
// Observe in the independent notification-shadow namespace; no recipient is
// resolved and no delivery is attempted.
func PersistNotificationShadowResult(ctx context.Context, state StateStore, result NotificationShadowResult) error {
	if state == nil {
		return fmt.Errorf("notification shadow state store is required")
	}
	if err := result.Validate(); err != nil {
		return err
	}
	for _, group := range result.Groups {
		clusterID := group.Legacy.ClusterID
		if clusterID == 0 {
			clusterID = group.Shadow.ClusterID
		}
		data := models.JSONB{
			"shadow":              true,
			"notification_shadow": true,
			"extension_key":       result.ExtensionKey,
			"rule_key":            result.RuleKey,
			"comparison_phase":    normalizedShadowResultPhase(result.ComparisonPhase),
			"group_key":           group.GroupKey,
			"legacy_plan":         group.Legacy,
			"shadow_plan":         group.Shadow,
			"mismatch":            group.Mismatch,
			"mismatch_categories": group.MismatchCategories,
			"mismatch_reasons":    group.MismatchReasons,
			"compared_at":         result.ComparedAt.UTC(),
			"evaluation_id":       result.EvaluationID,
			"evaluated_at":        result.EvaluatedAt.UTC(),
			"snapshot_cutoff":     result.SnapshotCutoff.UTC(),
		}
		key := StateKey{
			ExtensionKey: NotificationShadowExtensionKey(result.ExtensionKey),
			RuleKey:      result.RuleKey,
			ClusterID:    clusterID,
			ObjectType:   "notification_plan",
			ObjectKey:    StableObjectKey(group.GroupKey),
		}
		if err := state.Observe(ctx, key, StateObservation{ObservedAt: timePointer(result.ComparedAt), Data: data}); err != nil {
			return err
		}
	}
	return nil
}
