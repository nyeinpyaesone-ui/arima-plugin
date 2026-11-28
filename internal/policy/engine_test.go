package policy

import (
	"errors"
	"testing"
)

func TestNewEngineRejectsInvalidOrAmbiguousPolicies(t *testing.T) {
	cases := []struct {
		name    string
		version string
		rules   []Rule
	}{
		{name: "missing version", rules: []Rule{{ID: "r1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow}}},
		{name: "invalid action", version: "v1", rules: []Rule{{ID: "r1", ActionType: "customer", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow}}},
		{name: "invalid permission", version: "v1", rules: []Rule{{ID: "r1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer", Effect: EffectAllow}}},
		{name: "duplicate action rule", version: "v1", rules: []Rule{
			{ID: "r1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow},
			{ID: "r2", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectDeny},
		}},
		{name: "duplicate rule ID", version: "v1", rules: []Rule{
			{ID: "same", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow},
			{ID: "same", ActionType: "customer.read", ResourceType: "customer", RequiredPermission: "customer.read", Effect: EffectAllow},
		}},
		{name: "approval without permission", version: "v1", rules: []Rule{{ID: "r1", ActionType: "payment.execute", ResourceType: "payment", RequiredPermission: "payment.execute", Effect: EffectAllow, RequireApproval: true}}},
		{name: "independent approver without approval", version: "v1", rules: []Rule{{ID: "r1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow, RequireIndependentApprover: true}}},
		{name: "deny cannot require approval", version: "v1", rules: []Rule{{ID: "r1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectDeny, RequireApproval: true, ApprovalPermission: "action.approve"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewEngine(tc.version, tc.rules); !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("NewEngine error = %v, want ErrInvalidPolicy", err)
			}
		})
	}
}

func TestEvaluateIsDenyByDefaultAndRequiresExactTrustedPermission(t *testing.T) {
	engine, err := NewEngine("policy-v1", []Rule{
		{ID: "customer-create-v1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow},
		{ID: "customer-delete-v1", ActionType: "customer.delete", ResourceType: "customer", RequiredPermission: "customer.delete", Effect: EffectDeny},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		request     Request
		wantAllowed bool
		wantReason  string
	}{
		{name: "unknown action", request: Request{ActionType: "customer.archive", ResourceType: "customer", ActorSubject: "user-1", GrantedPermission: "customer.write"}, wantReason: "policy_not_found"},
		{name: "wrong permission", request: Request{ActionType: "customer.create", ResourceType: "customer", ActorSubject: "user-1", GrantedPermission: "customer.read"}, wantReason: "permission_denied"},
		{name: "missing permission", request: Request{ActionType: "customer.create", ResourceType: "customer", ActorSubject: "user-1"}, wantReason: "permission_denied"},
		{name: "explicit deny", request: Request{ActionType: "customer.delete", ResourceType: "customer", ActorSubject: "user-1", GrantedPermission: "customer.delete"}, wantReason: "policy_denied"},
		{name: "allowed", request: Request{ActionType: "customer.create", ResourceType: "customer", ActorSubject: "user-1", GrantedPermission: "customer.write"}, wantAllowed: true, wantReason: "allowed"},
		{name: "invalid request", request: Request{ActionType: "customer", ResourceType: "customer", ActorSubject: "user-1", GrantedPermission: "customer.write"}, wantReason: "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := engine.Evaluate(tc.request)
			if got.Allowed != tc.wantAllowed || got.ReasonCode != tc.wantReason || got.PolicyVersion != "policy-v1" {
				t.Fatalf("decision = %#v", got)
			}
		})
	}
}

func TestEvaluateApprovalEnforcesPermissionAndSeparationOfDuties(t *testing.T) {
	engine, err := NewEngine("policy-v1", []Rule{
		{ID: "supplier-payment-v1", ActionType: "supplier_payment.execute", ResourceType: "supplier_payment", RequiredPermission: "supplier_payment.execute", Effect: EffectAllow, RequireApproval: true, ApprovalPermission: "supplier_payment.approve", RequireIndependentApprover: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		request     ApprovalRequest
		wantAllowed bool
		wantReason  string
	}{
		{name: "self approval", request: ApprovalRequest{ActionType: "supplier_payment.execute", ResourceType: "supplier_payment", ProposerSubject: "user-1", ApproverSubject: "user-1", GrantedPermission: "supplier_payment.approve"}, wantReason: "separation_of_duties_violation"},
		{name: "wrong permission", request: ApprovalRequest{ActionType: "supplier_payment.execute", ResourceType: "supplier_payment", ProposerSubject: "user-1", ApproverSubject: "user-2", GrantedPermission: "customer.write"}, wantReason: "approver_permission_denied"},
		{name: "independent approver", request: ApprovalRequest{ActionType: "supplier_payment.execute", ResourceType: "supplier_payment", ProposerSubject: "user-1", ApproverSubject: "user-2", GrantedPermission: "supplier_payment.approve"}, wantAllowed: true, wantReason: "approval_allowed"},
		{name: "invalid identity", request: ApprovalRequest{ActionType: "supplier_payment.execute", ResourceType: "supplier_payment", ProposerSubject: "user-1", GrantedPermission: "supplier_payment.approve"}, wantReason: "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := engine.EvaluateApproval(tc.request)
			if got.Allowed != tc.wantAllowed || got.ReasonCode != tc.wantReason || got.PolicyVersion != "policy-v1" {
				t.Fatalf("decision = %#v", got)
			}
		})
	}
}

func TestEvaluateApprovalRejectsWhenApprovalIsNotRequired(t *testing.T) {
	engine, err := NewEngine("policy-v1", []Rule{{ID: "customer-create-v1", ActionType: "customer.create", ResourceType: "customer", RequiredPermission: "customer.write", Effect: EffectAllow}})
	if err != nil {
		t.Fatal(err)
	}
	got := engine.EvaluateApproval(ApprovalRequest{ActionType: "customer.create", ResourceType: "customer", ProposerSubject: "user-1", ApproverSubject: "user-2", GrantedPermission: "customer.write"})
	if got.Allowed || got.ReasonCode != "approval_not_required" {
		t.Fatalf("decision = %#v", got)
	}
}

func TestNilEngineFailsClosed(t *testing.T) {
	var engine *Engine
	if got := engine.Evaluate(Request{}); got.Allowed || got.ReasonCode != "policy_engine_unavailable" {
		t.Fatalf("decision = %#v", got)
	}
	if got := engine.EvaluateApproval(ApprovalRequest{}); got.Allowed || got.ReasonCode != "policy_engine_unavailable" {
		t.Fatalf("decision = %#v", got)
	}
}
