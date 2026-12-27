package provider

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ConfigDirector/terraform-provider-configdirector/internal/client"
)

var prerequisiteOperators = []string{"is one of", "is NOT one of"}

type prerequisiteModel struct {
	ConfigId     types.String `tfsdk:"config_id"`
	Operator     types.String `tfsdk:"operator"`
	TargetValues types.Set    `tfsdk:"target_values"`
}

var prerequisiteType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"config_id":     types.StringType,
	"operator":      types.StringType,
	"target_values": types.SetType{ElemType: types.StringType},
}}

func prerequisitesAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Optional: true,
		Description: "What other configs of the project must serve a context before this config's rules run for it, " +
			"in this environment. Every prerequisite must be met. A context that does not meet one is served " +
			"prerequisites_not_met_value, and no rule runs for it. Left out, the config has no prerequisites, and an " +
			"apply removes the ones added outside Terraform. ConfigDirector refuses a prerequisite that would make " +
			"two configs depend on each other, directly or through other configs.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"config_id": schema.StringAttribute{
					Required: true,
					Description: "The id of the config this one depends on: a boolean, enum, string or integer config " +
						"of the same project. Reference the id attribute of its configdirector_config, so that " +
						"Terraform creates that config first. To delete that config and keep this one, remove the " +
						"prerequisite in one apply and the config in the next.",
				},
				"operator": schema.StringAttribute{
					Required: true,
					Description: "\"is one of\" when the other config must serve one of target_values, or " +
						"\"is NOT one of\" when it must serve none of them.",
					Validators: []validator.String{stringvalidator.OneOf(prerequisiteOperators...)},
				},
				"target_values": schema.SetAttribute{
					Required:    true,
					ElementType: types.StringType,
					Description: "The values of the other config to compare with, such as [true] or [\"gold\", " +
						"\"platinum\"]. At least one, and each a value that config can serve.",
				},
			},
		},
	}
}

func prerequisitesIn(ctx context.Context, list types.List) ([]client.Prerequisite, diag.Diagnostics) {
	var declared []prerequisiteModel
	diagnostics := list.ElementsAs(ctx, &declared, false)
	prerequisites := make([]client.Prerequisite, len(declared))
	for i, prerequisite := range declared {
		var targetValues []string
		diagnostics.Append(prerequisite.TargetValues.ElementsAs(ctx, &targetValues, false)...)
		prerequisites[i] = client.Prerequisite{
			ConfigID:     prerequisite.ConfigId.ValueString(),
			Operator:     prerequisite.Operator.ValueString(),
			TargetValues: targetValues,
		}
	}
	return prerequisites, diagnostics
}

func distinctTargetValues(prerequisite client.Prerequisite) []string {
	return slices.Compact(slices.Sorted(slices.Values(prerequisite.TargetValues)))
}

func prerequisitesListValue(ctx context.Context, saved []client.Prerequisite, prior types.List) (types.List, diag.Diagnostics) {
	priorIsEmptyList := !prior.IsNull() && len(prior.Elements()) == 0
	if len(saved) == 0 && !priorIsEmptyList {
		return types.ListNull(prerequisiteType), nil
	}

	var diagnostics diag.Diagnostics
	models := make([]prerequisiteModel, len(saved))
	for i, prerequisite := range saved {
		targetValues, targetValuesDiagnostics := types.SetValueFrom(ctx, types.StringType, distinctTargetValues(prerequisite))
		diagnostics.Append(targetValuesDiagnostics...)
		models[i] = prerequisiteModel{
			ConfigId:     stringValue(prerequisite.ConfigID),
			Operator:     stringValue(prerequisite.Operator),
			TargetValues: targetValues,
		}
	}
	list, listDiagnostics := types.ListValueFrom(ctx, prerequisiteType, models)
	diagnostics.Append(listDiagnostics...)
	return list, diagnostics
}
