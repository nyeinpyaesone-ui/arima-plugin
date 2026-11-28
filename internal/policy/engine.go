package policy

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type Effect string

const (
	EffectAllow Effect = "allow"
	EffectDeny  Effect = "deny"
)

var (
	ErrInvalidPolicy  = errors.New("invalid policy definition")
	actionPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
	resourcePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	permissionPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
)

// Rule is an explicit, exact-match policy. Rules must come from a trusted
// policy source; callers must never build rules from model output or request data.
type Rule struct {
	ID                         string `json:"id"`
	ActionType                 string `json:"action_type"`
	ResourceType               string `json:"resource_type"`
	RequiredPermission         string `json:"required_permission"`
	Effect                     Effect `json:"effect"`
	RequireApproval            bool   `json:"require_approval"`
	ApprovalPermission         string `json:"approval_permission,omitempty"`
	RequireIndependentApprover bool   `json:"require_independent_approver"`
}

type Request struct {
	ActionType        string
	ResourceType      string
	ActorSubject      string
	GrantedPermission string // Exact permission proven by the trusted tenant authorization layer.
}

type Decision struct {
	Allowed                     bool   `json:"allowed"`
	RequiresApproval            bool   `json:"requires_approval"`
	RequiresIndependentApprover bool   `json:"requires_independent_approver"`
	PolicyVersion               string `json:"policy_version"`
	RuleID                      string `json:"rule_id,omitempty"`
	ReasonCode                  string `json:"reason_code"`
}

type ApprovalRequest struct {
	ActionType        string
	ResourceType      string
	ProposerSubject   string
	ApproverSubject   string
	GrantedPermission string // Exact approval permission proven inside the tenant transaction.
}

type ApprovalDecision struct {
	Allowed       bool   `json:"allowed"`
	ReasonCode    string `json:"reason_code"`
	PolicyVersion string `json:"policy_version"`
	RuleID        string `json:"rule_id,omitempty"`
}

type Engine struct {
	version string
	rules   map[string]Rule
}

func NewEngine(version string, rules []Rule) (*Engine, error) {
	version = strings.TrimSpace(version)
	if version == "" || len(version) > 64 {
		return nil, fmt.Errorf("%w: policy version is required and must be at most 64 characters", ErrInvalidPolicy)
	}
	compiled := make(map[string]Rule, len(rules))
	ids := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		rule.ID = strings.TrimSpace(rule.ID)
		rule.ActionType = strings.TrimSpace(rule.ActionType)
		rule.ResourceType = strings.TrimSpace(rule.ResourceType)
		rule.RequiredPermission = strings.TrimSpace(rule.RequiredPermission)
		rule.ApprovalPermission = strings.TrimSpace(rule.ApprovalPermission)
		if rule.ID == "" || len(rule.ID) > 100 || !actionPattern.MatchString(rule.ActionType) ||
			!resourcePattern.MatchString(rule.ResourceType) || !permissionPattern.MatchString(rule.RequiredPermission) {
			return nil, fmt.Errorf("%w: rule identity, action, resource, and permission must be valid", ErrInvalidPolicy)
		}
		if _, exists := ids[rule.ID]; exists {
			return nil, fmt.Errorf("%w: duplicate rule ID %q", ErrInvalidPolicy, rule.ID)
		}
		ids[rule.ID] = struct{}{}
		if rule.Effect != EffectAllow && rule.Effect != EffectDeny {
			return nil, fmt.Errorf("%w: rule %q has unsupported effect", ErrInvalidPolicy, rule.ID)
		}
		if rule.Effect == EffectDeny && (rule.RequireApproval || rule.RequireIndependentApprover || rule.ApprovalPermission != "") {
			return nil, fmt.Errorf("%w: deny rule %q cannot request approval", ErrInvalidPolicy, rule.ID)
		}
		if rule.RequireApproval && !permissionPattern.MatchString(rule.ApprovalPermission) {
			return nil, fmt.Errorf("%w: approval rule %q must declare a valid approval permission", ErrInvalidPolicy, rule.ID)
		}
		if !rule.RequireApproval && rule.ApprovalPermission != "" {
			return nil, fmt.Errorf("%w: rule %q declares an approval permission without requiring approval", ErrInvalidPolicy, rule.ID)
		}
		if rule.RequireIndependentApprover && !rule.RequireApproval {
			return nil, fmt.Errorf("%w: rule %q requires independent approval without approval", ErrInvalidPolicy, rule.ID)
		}
		key := ruleKey(rule.ActionType, rule.ResourceType)
		if _, exists := compiled[key]; exists {
			return nil, fmt.Errorf("%w: duplicate action/resource rule %q", ErrInvalidPolicy, key)
		}
		compiled[key] = rule
	}
	return &Engine{version: version, rules: compiled}, nil
}

// Evaluate is deterministic and deny-by-default. GrantedPermission must be
// the exact rule permission returned by the trusted tenant authorization layer.
func (e *Engine) Evaluate(request Request) Decision {
	decision := Decision{ReasonCode: "policy_engine_unavailable"}
	if e == nil {
		return decision
	}
	decision.PolicyVersion = e.version
	decision.ReasonCode = "policy_not_found"
	request.ActionType = strings.TrimSpace(request.ActionType)
	request.ResourceType = strings.TrimSpace(request.ResourceType)
	request.ActorSubject = strings.TrimSpace(request.ActorSubject)
	request.GrantedPermission = strings.TrimSpace(request.GrantedPermission)
	if !actionPattern.MatchString(request.ActionType) || !resourcePattern.MatchString(request.ResourceType) || request.ActorSubject == "" {
		decision.ReasonCode = "invalid_request"
		return decision
	}
	rule, exists := e.rules[ruleKey(request.ActionType, request.ResourceType)]
	if !exists {
		return decision
	}
	decision.RuleID = rule.ID
	if rule.Effect == EffectDeny {
		decision.ReasonCode = "policy_denied"
		return decision
	}
	if request.GrantedPermission != rule.RequiredPermission {
		decision.ReasonCode = "permission_denied"
		return decision
	}
	decision.Allowed = true
	decision.RequiresApproval = rule.RequireApproval
	decision.RequiresIndependentApprover = rule.RequireIndependentApprover
	decision.ReasonCode = "allowed"
	return decision
}

// EvaluateApproval enforces approval policy and separation of duties. The
// caller must prove the exact ApprovalPermission in the same tenant transaction
// used to persist the approval decision.
func (e *Engine) EvaluateApproval(request ApprovalRequest) ApprovalDecision {
	decision := ApprovalDecision{ReasonCode: "policy_engine_unavailable"}
	if e == nil {
		return decision
	}
	decision.PolicyVersion = e.version
	decision.ReasonCode = "policy_not_found"
	request.ActionType = strings.TrimSpace(request.ActionType)
	request.ResourceType = strings.TrimSpace(request.ResourceType)
	request.ProposerSubject = strings.TrimSpace(request.ProposerSubject)
	request.ApproverSubject = strings.TrimSpace(request.ApproverSubject)
	request.GrantedPermission = strings.TrimSpace(request.GrantedPermission)
	if !actionPattern.MatchString(request.ActionType) || !resourcePattern.MatchString(request.ResourceType) ||
		request.ProposerSubject == "" || request.ApproverSubject == "" {
		decision.ReasonCode = "invalid_request"
		return decision
	}
	rule, exists := e.rules[ruleKey(request.ActionType, request.ResourceType)]
	if !exists {
		return decision
	}
	decision.RuleID = rule.ID
	if rule.Effect != EffectAllow {
		decision.ReasonCode = "policy_denied"
		return decision
	}
	if !rule.RequireApproval {
		decision.ReasonCode = "approval_not_required"
		return decision
	}
	if request.GrantedPermission != rule.ApprovalPermission {
		decision.ReasonCode = "approver_permission_denied"
		return decision
	}
	if rule.RequireIndependentApprover && request.ProposerSubject == request.ApproverSubject {
		decision.ReasonCode = "separation_of_duties_violation"
		return decision
	}
	decision.Allowed = true
	decision.ReasonCode = "approval_allowed"
	return decision
}

func ruleKey(actionType, resourceType string) string {
	return actionType + "/" + resourceType
}
