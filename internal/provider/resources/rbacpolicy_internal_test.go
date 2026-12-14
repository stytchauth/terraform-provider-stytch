package resources

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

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
