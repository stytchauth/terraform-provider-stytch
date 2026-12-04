package resources

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stytchauth/stytch-management-go/v3/pkg/models/rbacpolicy"
)

func perm(resourceID string, actions ...string) rbacpolicy.Permission {
	return rbacpolicy.Permission{ResourceID: resourceID, Actions: actions}
}

// modelFrom returns the model reloaded from p with no prior values, so every list
// is in p's order.
func modelFrom(t *testing.T, p rbacpolicy.Policy) rbacPolicyModel {
	t.Helper()
	m := rbacPolicyModel{
		ProjectSlug:     types.StringValue("project"),
		EnvironmentSlug: types.StringValue("test"),
		StytchMember:    types.ObjectNull(rbacPolicyDefaultRoleModel{}.AttributeTypes()),
		StytchAdmin:     types.ObjectNull(rbacPolicyDefaultRoleModel{}.AttributeTypes()),
		StytchUser:      types.ObjectNull(rbacPolicyDefaultRoleModel{}.AttributeTypes()),
		StytchResources: types.ListNull(types.ObjectType{AttrTypes: rbacPolicyResourceModel{}.AttributeTypes()}),
		CustomRoles:     types.ListNull(types.ObjectType{AttrTypes: rbacPolicyRoleModel{}.AttributeTypes()}),
		CustomResources: types.ListNull(types.ObjectType{AttrTypes: rbacPolicyResourceModel{}.AttributeTypes()}),
		CustomScopes:    types.ListNull(types.ObjectType{AttrTypes: rbacPolicyScopeModel{}.AttributeTypes()}),
	}
	if diags := m.reloadFromPolicy(context.Background(), p); diags.HasError() {
		t.Fatal(diags)
	}
	return m
}

func TestReloadFromPolicyKeepsPriorOrder(t *testing.T) {
	prior := rbacpolicy.Policy{
		StytchMember:    &rbacpolicy.DefaultRole{Permissions: []rbacpolicy.Permission{perm("doc", "read"), perm("card", "read")}},
		CustomResources: []rbacpolicy.Resource{{ResourceID: "doc", AvailableActions: []string{"write", "read"}}, {ResourceID: "card"}},
		CustomRoles: []rbacpolicy.Role{
			{RoleID: "viewer", Permissions: []rbacpolicy.Permission{perm("doc", "write", "read"), perm("card", "read")}},
			{RoleID: "removed"},
			{RoleID: "admin"},
		},
		CustomScopes: []rbacpolicy.Scope{{Scope: "b"}, {Scope: "a"}},
	}
	api := rbacpolicy.Policy{
		StytchMember:    &rbacpolicy.DefaultRole{Permissions: []rbacpolicy.Permission{perm("card", "read"), perm("doc", "read")}},
		CustomResources: []rbacpolicy.Resource{{ResourceID: "new"}, {ResourceID: "card"}, {ResourceID: "doc", AvailableActions: []string{"delete", "read", "write"}}},
		CustomRoles: []rbacpolicy.Role{
			{RoleID: "new"},
			{RoleID: "admin"},
			{RoleID: "viewer", Permissions: []rbacpolicy.Permission{perm("new", "read"), perm("card", "read"), perm("doc", "read", "write")}},
		},
		CustomScopes: []rbacpolicy.Scope{{Scope: "a"}, {Scope: "b"}},
	}
	want := rbacpolicy.Policy{
		StytchMember:    &rbacpolicy.DefaultRole{Permissions: []rbacpolicy.Permission{perm("doc", "read"), perm("card", "read")}},
		CustomResources: []rbacpolicy.Resource{{ResourceID: "doc", AvailableActions: []string{"write", "read", "delete"}}, {ResourceID: "card"}, {ResourceID: "new"}},
		CustomRoles: []rbacpolicy.Role{
			{RoleID: "viewer", Permissions: []rbacpolicy.Permission{perm("doc", "write", "read"), perm("card", "read"), perm("new", "read")}},
			{RoleID: "admin"},
			{RoleID: "new"},
		},
		CustomScopes: []rbacpolicy.Scope{{Scope: "b"}, {Scope: "a"}},
	}

	got := modelFrom(t, prior)
	if diags := got.reloadFromPolicy(context.Background(), api); diags.HasError() {
		t.Fatal(diags)
	}
	if want := modelFrom(t, want); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// A plan has unknown values wherever the configuration leaves a computed attribute
// unset. The known keys still order the API result.
func TestReloadFromPolicyWithUnknownPlanValues(t *testing.T) {
	permType := types.ObjectType{AttrTypes: rbacPolicyPermissionModel{}.AttributeTypes()}
	roleType := types.ObjectType{AttrTypes: rbacPolicyRoleModel{}.AttributeTypes()}
	role := func(id string) attr.Value {
		return types.ObjectValueMust(roleType.AttrTypes, map[string]attr.Value{
			"role_id":     types.StringValue(id),
			"description": types.StringUnknown(),
			"permissions": types.ListUnknown(permType),
		})
	}
	plan := modelFrom(t, rbacpolicy.Policy{})
	plan.CustomRoles = types.ListValueMust(roleType, []attr.Value{role("viewer"), role("admin")})
	plan.CustomResources = types.ListUnknown(types.ObjectType{AttrTypes: rbacPolicyResourceModel{}.AttributeTypes()})

	api := rbacpolicy.Policy{
		CustomRoles:     []rbacpolicy.Role{{RoleID: "admin"}, {RoleID: "viewer"}},
		CustomResources: []rbacpolicy.Resource{{ResourceID: "doc"}},
	}
	if diags := plan.reloadFromPolicy(context.Background(), api); diags.HasError() {
		t.Fatal(diags)
	}
	want := modelFrom(t, rbacpolicy.Policy{
		CustomRoles:     []rbacpolicy.Role{api.CustomRoles[1], api.CustomRoles[0]},
		CustomResources: api.CustomResources,
	})
	if !reflect.DeepEqual(plan, want) {
		t.Fatalf("got %v\nwant %v", plan, want)
	}
}

func TestUpgradeRBACPolicyStateV1ToV2SortsByKey(t *testing.T) {
	ctx := context.Background()
	upgrader := (&rbacPolicyResource{}).UpgradeState(ctx)[1]
	state := func(customRoles string) tftypes.Value {
		raw := &tfprotov6.RawState{JSON: []byte(`{"project_slug": "project", "custom_roles": ` + customRoles + `}`)}
		v, err := raw.Unmarshal(upgrader.PriorSchema.Type().TerraformType(ctx))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	req := resource.UpgradeStateRequest{State: &tfsdk.State{Schema: *upgrader.PriorSchema, Raw: state(`[
		{"role_id": "viewer", "permissions": [{"resource_id": "doc", "actions": ["write", "read"]}, {"resource_id": "card", "actions": ["read"]}]},
		{"role_id": "admin", "permissions": []}
	]`)}}
	resp := resource.UpgradeStateResponse{State: tfsdk.State{Schema: *upgrader.PriorSchema}}
	upgrader.StateUpgrader(ctx, req, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}

	want := state(`[
		{"role_id": "admin", "permissions": []},
		{"role_id": "viewer", "permissions": [{"resource_id": "card", "actions": ["read"]}, {"resource_id": "doc", "actions": ["read", "write"]}]}
	]`)
	if !resp.State.Raw.Equal(want) {
		t.Fatalf("got %s\nwant %s", resp.State.Raw, want)
	}
}

func TestUniqueAttributeValidator(t *testing.T) {
	ctx := context.Background()
	roleType := types.ObjectType{AttrTypes: map[string]attr.Type{"role_id": types.StringType}}
	role := func(id types.String) attr.Value {
		return types.ObjectValueMust(roleType.AttrTypes, map[string]attr.Value{"role_id": id})
	}
	for _, tc := range []struct {
		name       string
		value      types.List
		wantErrors int
	}{
		{"unique", types.ListValueMust(roleType, []attr.Value{role(types.StringValue("a")), role(types.StringValue("b"))}), 0},
		{"duplicate", types.ListValueMust(roleType, []attr.Value{role(types.StringValue("a")), role(types.StringValue("b")), role(types.StringValue("a"))}), 1},
		{"unknown keys", types.ListValueMust(roleType, []attr.Value{role(types.StringUnknown()), role(types.StringUnknown())}), 0},
		{"null list", types.ListNull(roleType), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &validator.ListResponse{}
			uniqueAttribute("role_id").ValidateList(ctx, validator.ListRequest{
				Path:        path.Root("custom_roles"),
				ConfigValue: tc.value,
			}, resp)
			if got := resp.Diagnostics.ErrorsCount(); got != tc.wantErrors {
				t.Fatalf("got %d errors, want %d: %v", got, tc.wantErrors, resp.Diagnostics)
			}
		})
	}
}
