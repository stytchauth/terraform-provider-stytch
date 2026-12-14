package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// State written by v3.5.1, which modelled the policy as sets, has to stay readable at
// schema version 1 so that switching between it and this provider needs no migration.
func TestRBACPolicyReadsSetStateAtVersion1(t *testing.T) {
	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}

	resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: "stytch_rbac_policy",
		Version:  1,
		RawState: &tfprotov6.RawState{JSON: []byte(`{
			"id": "project.test",
			"project_slug": "project",
			"environment_slug": "test",
			"custom_roles": [
				{"role_id": "viewer", "description": "", "permissions": [{"resource_id": "doc", "actions": ["write", "read"]}]},
				{"role_id": "admin", "description": "", "permissions": []}
			]
		}`)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		t.Errorf("%s: %s", d.Summary, d.Detail)
	}
	if t.Failed() {
		return
	}

	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	state, err := resp.UpgradedState.Unmarshal(schemas.ResourceSchemas["stytch_rbac_policy"].ValueType())
	if err != nil {
		t.Fatal(err)
	}
	roles, _, err := tftypes.WalkAttributePath(state, tftypes.NewAttributePath().WithAttributeName("custom_roles"))
	if err != nil {
		t.Fatal(err)
	}
	rolesValue, ok := roles.(tftypes.Value)
	if !ok {
		t.Fatalf("custom_roles is %T, want tftypes.Value", roles)
	}
	var elems []tftypes.Value
	if err := rolesValue.As(&elems); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, e := range elems {
		var attrs map[string]tftypes.Value
		_ = e.As(&attrs)
		var id string
		_ = attrs["role_id"].As(&id)
		ids = append(ids, id)
	}
	if len(ids) != 2 || ids[0] != "viewer" || ids[1] != "admin" {
		t.Fatalf("custom_roles = %v, want [viewer admin]", ids)
	}
}
