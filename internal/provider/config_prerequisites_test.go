package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/ConfigDirector/terraform-provider-configdirector/internal/client"
)

const storefrontProjectID = "1f0c5a7e-2b3d-4c4e-8f5a-6b7c8d9e0f1a"
const storefrontProductionID = "2a1d6b8f-3c4e-4d5f-9a6b-7c8d9e0f1a2b"
const newCheckoutConfigID = "5d0e6c1a-9b7e-4f2a-8c3d-0e1f2a3b4c5d"
const expressPayPath = "/v1/projects/" + storefrontProjectID + "/configs/express-pay"

type expressPayAPI struct {
	savedPrerequisites []any
	savedNotMetValue   any
	saves              []map[string]any
	refusalOfSaves     string
	refusalOfDeletion  string
}

func (api *expressPayAPI) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	switch {
	case request.Method == http.MethodGet && request.URL.Path == "/v1/projects":
		deletionProtectionStubJSON(response, http.StatusOK, `[{"id":"`+storefrontProjectID+`","slug":"storefront","name":"Storefront"}]`)
	case request.Method == http.MethodGet && request.URL.Path == "/v1/projects/"+storefrontProjectID+"/environments":
		deletionProtectionStubJSON(response, http.StatusOK, `[{"id":"`+storefrontProductionID+`","slug":"production","name":"Production"}]`)
	case request.Method == http.MethodGet && request.URL.Path == expressPayPath:
		target := map[string]any{
			"id": "1", "defaultValue": "true", "rules": []any{}, "prerequisites": api.savedPrerequisites,
			"environment": map[string]any{"id": storefrontProductionID, "slug": "production", "name": "Production"},
		}
		if api.savedNotMetValue != nil {
			target["prerequisitesNotMetValue"] = api.savedNotMetValue
		}
		respondWithJSON(response, http.StatusOK, map[string]any{
			"id": "3b2e7c9a-4d5f-4e6a-8b7c-8d9e0f1a2b3c", "projectId": storefrontProjectID, "key": "express-pay",
			"role": "flag", "lifetime": "temporary", "type": "boolean", "targets": []any{target},
		})
	case request.Method == http.MethodPut && request.URL.Path == expressPayPath+"/targets":
		if api.refusalOfSaves != "" {
			deletionProtectionStubJSON(response, http.StatusBadRequest, api.refusalOfSaves)
			return
		}
		var save map[string]any
		_ = json.NewDecoder(request.Body).Decode(&save)
		api.saves = append(api.saves, save)
		api.savedPrerequisites = []any{}
		if prerequisites, sent := save["prerequisites"].([]any); sent {
			for _, sentPrerequisite := range prerequisites {
				prerequisite := sentPrerequisite.(map[string]any)
				api.savedPrerequisites = append(api.savedPrerequisites, map[string]any{
					"configId": prerequisite["configId"], "configKey": "new-checkout",
					"operator": prerequisite["operator"], "targetValues": prerequisite["targetValues"],
				})
			}
		}
		api.savedNotMetValue = save["prerequisitesNotMetValue"]
		respondWithJSON(response, http.StatusOK, map[string]any{})
	case request.Method == http.MethodDelete && request.URL.Path == expressPayPath:
		deletionProtectionStubJSON(response, http.StatusConflict, api.refusalOfDeletion)
	default:
		deletionProtectionStubJSON(response, http.StatusNotFound, `{}`)
	}
}

func savedPrerequisiteOnNewCheckout(targetValues ...string) map[string]any {
	return map[string]any{
		"configId": newCheckoutConfigID, "configKey": "new-checkout", "operator": "is one of", "targetValues": targetValues,
	}
}

func (api *expressPayAPI) latestSave(t *testing.T) map[string]any {
	t.Helper()

	if len(api.saves) == 0 {
		t.Fatal("expected the provider to save the targeting rules")
	}
	return api.saves[len(api.saves)-1]
}

func requireSaveWithoutPrerequisites(t *testing.T, save map[string]any) {
	t.Helper()

	prerequisites, _ := save["prerequisites"].([]any)
	if len(prerequisites) != 0 || save["prerequisitesNotMetValue"] != nil {
		t.Fatalf("expected a save without prerequisites and without a not-met value, got %v", save)
	}
}

func targetingRulesProtocol(t *testing.T, api http.Handler) resourceProtocol {
	t.Helper()

	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	return newResourceProtocol(t, "configdirector_config_targeting_rules", server.URL, "prerequisites-test-token")
}

func prerequisitesOf(t *testing.T, protocol resourceProtocol, prerequisites ...tftypes.Value) tftypes.Value {
	t.Helper()

	return tftypes.NewValue(protocol.attribute(t, "prerequisites").ValueType(), prerequisites)
}

func prerequisiteOnNewCheckout(t *testing.T, protocol resourceProtocol, operator string, targetValues ...string) tftypes.Value {
	t.Helper()

	listOfPrerequisites := protocol.attribute(t, "prerequisites").ValueType().(tftypes.List)
	return tftypes.NewValue(listOfPrerequisites.ElementType, map[string]tftypes.Value{
		"config_id":     tftypes.NewValue(tftypes.String, newCheckoutConfigID),
		"operator":      tftypes.NewValue(tftypes.String, operator),
		"target_values": stringSetOf(targetValues...),
	})
}

func expressPayTargetingRules(t *testing.T, protocol resourceProtocol) *tfprotov6.DynamicValue {
	t.Helper()

	return protocol.config(t, map[string]tftypes.Value{
		"project_id":       tftypes.NewValue(tftypes.String, storefrontProjectID),
		"config_key":       tftypes.NewValue(tftypes.String, "express-pay"),
		"environment_slug": tftypes.NewValue(tftypes.String, "production"),
		"default_value":    tftypes.NewValue(tftypes.String, "true"),
	})
}

func expressPayTargetingRulesWithPrerequisites(t *testing.T, protocol resourceProtocol, prerequisites, notMetValue tftypes.Value) *tfprotov6.DynamicValue {
	t.Helper()

	values := protocol.values(t, expressPayTargetingRules(t, protocol))
	values["prerequisites"] = prerequisites
	values["prerequisites_not_met_value"] = notMetValue
	return protocol.config(t, values)
}

func expressPayBehindNewCheckout(t *testing.T, protocol resourceProtocol) *tfprotov6.DynamicValue {
	t.Helper()

	return expressPayTargetingRulesWithPrerequisites(
		t, protocol,
		prerequisitesOf(t, protocol, prerequisiteOnNewCheckout(t, protocol, "is one of", "true")),
		tftypes.NewValue(tftypes.String, "false"),
	)
}

func TestConfigPrerequisites_applySavesThePrerequisitesAndTheNotMetValue(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)

	protocol.apply(t, protocol.absent(t), expressPayBehindNewCheckout(t, protocol))

	expected := map[string]any{
		"environmentId": storefrontProductionID, "defaultValue": "true", "rules": []any{},
		"prerequisites": []any{map[string]any{
			"configId": newCheckoutConfigID, "operator": "is one of", "targetValues": []any{"true"},
		}},
		"prerequisitesNotMetValue": "false",
	}
	if save := api.latestSave(t); !reflect.DeepEqual(save, expected) {
		t.Fatalf("expected the save %v, got %v", expected, save)
	}
}

func TestConfigPrerequisites_updateSavesAChangedPrerequisite(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	state := protocol.apply(t, protocol.absent(t), expressPayBehindNewCheckout(t, protocol))

	protocol.apply(t, state, expressPayTargetingRulesWithPrerequisites(
		t, protocol,
		prerequisitesOf(t, protocol, prerequisiteOnNewCheckout(t, protocol, "is NOT one of", "false")),
		tftypes.NewValue(tftypes.String, "true"),
	))

	save := api.latestSave(t)
	expectedPrerequisites := []any{map[string]any{
		"configId": newCheckoutConfigID, "operator": "is NOT one of", "targetValues": []any{"false"},
	}}
	if !reflect.DeepEqual(save["prerequisites"], expectedPrerequisites) || save["prerequisitesNotMetValue"] != "true" {
		t.Fatalf("expected the prerequisites %v and the not-met value true, got %v", expectedPrerequisites, save)
	}
}

func TestConfigPrerequisites_planAfterApplyAndRefreshChangesNothing(t *testing.T) {
	protocol := targetingRulesProtocol(t, &expressPayAPI{})
	configuration := expressPayBehindNewCheckout(t, protocol)

	state := protocol.refresh(t, protocol.apply(t, protocol.absent(t), configuration))

	protocol.requireNoPlannedChange(t, state, configuration)
}

func TestConfigPrerequisites_omittedSavesNoneAndPlansNoChange(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	configuration := expressPayTargetingRules(t, protocol)

	state := protocol.refresh(t, protocol.apply(t, protocol.absent(t), configuration))

	requireSaveWithoutPrerequisites(t, api.latestSave(t))
	protocol.requireNoPlannedChange(t, state, configuration)
}

func TestConfigPrerequisites_emptyListSavesNoneAndPlansNoChange(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	configuration := expressPayTargetingRulesWithPrerequisites(
		t, protocol, prerequisitesOf(t, protocol), tftypes.NewValue(tftypes.String, nil),
	)

	state := protocol.refresh(t, protocol.apply(t, protocol.absent(t), configuration))

	requireSaveWithoutPrerequisites(t, api.latestSave(t))
	protocol.requireNoPlannedChange(t, state, configuration)
}

func TestConfigPrerequisites_removingTheAttributesRemovesThemFromTheConfig(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	state := protocol.apply(t, protocol.absent(t), expressPayBehindNewCheckout(t, protocol))

	configuration := expressPayTargetingRules(t, protocol)
	state = protocol.refresh(t, protocol.apply(t, state, configuration))

	requireSaveWithoutPrerequisites(t, api.latestSave(t))
	protocol.requireNoPlannedChange(t, state, configuration)
}

func TestConfigPrerequisites_onesAddedElsewhereArePlannedForRemoval(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	configuration := expressPayTargetingRules(t, protocol)
	state := protocol.apply(t, protocol.absent(t), configuration)
	api.savedPrerequisites = []any{savedPrerequisiteOnNewCheckout("true")}
	api.savedNotMetValue = "false"

	refreshed := protocol.refresh(t, state)

	found := protocol.values(t, refreshed)
	expected := prerequisitesOf(t, protocol, prerequisiteOnNewCheckout(t, protocol, "is one of", "true"))
	if !found["prerequisites"].Equal(expected) {
		t.Fatalf("expected the refresh to find %s, got %s", expected, found["prerequisites"])
	}
	if notMetValue := textOf(t, found["prerequisites_not_met_value"]); notMetValue != "false" {
		t.Fatalf("expected the refresh to find the not-met value false, got %s", notMetValue)
	}
	planned := protocol.plannedValues(t, refreshed, configuration)
	if !planned["prerequisites"].IsNull() || !planned["prerequisites_not_met_value"].IsNull() {
		t.Fatalf("expected the plan to remove both, got %s and %s", planned["prerequisites"], planned["prerequisites_not_met_value"])
	}
}

func TestConfigPrerequisites_onesRemovedElsewhereArePlannedAgain(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	configuration := expressPayBehindNewCheckout(t, protocol)
	state := protocol.apply(t, protocol.absent(t), configuration)
	api.savedPrerequisites, api.savedNotMetValue = []any{}, nil

	refreshed := protocol.refresh(t, state)

	if found := protocol.values(t, refreshed)["prerequisites"]; !found.IsNull() {
		t.Fatalf("expected the refresh to find no prerequisites, got %s", found)
	}
	planned := protocol.plannedValues(t, refreshed, configuration)["prerequisites"]
	expected := prerequisitesOf(t, protocol, prerequisiteOnNewCheckout(t, protocol, "is one of", "true"))
	if !planned.Equal(expected) {
		t.Fatalf("expected the plan to add %s, got %s", expected, planned)
	}
}

func TestConfigPrerequisites_onesRemovedElsewhereAndFromTheConfigurationPlanNoChange(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	state := protocol.apply(t, protocol.absent(t), expressPayBehindNewCheckout(t, protocol))
	api.savedPrerequisites, api.savedNotMetValue = []any{}, nil

	refreshed := protocol.refresh(t, state)

	protocol.requireNoPlannedChange(t, refreshed, expressPayTargetingRules(t, protocol))
}

func TestConfigPrerequisites_aTargetValueSavedTwiceElsewhereIsReadOnce(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	configuration := expressPayBehindNewCheckout(t, protocol)
	state := protocol.apply(t, protocol.absent(t), configuration)
	api.savedPrerequisites = []any{savedPrerequisiteOnNewCheckout("true", "true")}

	refreshed := protocol.refresh(t, state)

	protocol.requireNoPlannedChange(t, refreshed, configuration)
}

func TestConfigPrerequisites_importReadsThem(t *testing.T) {
	api := &expressPayAPI{
		savedPrerequisites: []any{savedPrerequisiteOnNewCheckout("true")},
		savedNotMetValue:   "false",
	}
	protocol := targetingRulesProtocol(t, api)

	imported := protocol.importByID(t, storefrontProjectID+"/express-pay/production")

	protocol.requireNoPlannedChange(t, imported, expressPayBehindNewCheckout(t, protocol))
}

func TestConfigPrerequisites_destroyClearsThem(t *testing.T) {
	api := &expressPayAPI{}
	protocol := targetingRulesProtocol(t, api)
	state := protocol.apply(t, protocol.absent(t), expressPayBehindNewCheckout(t, protocol))

	requireNoErrorDiagnostics(t, protocol.destroy(t, state))

	if len(api.saves) != 2 {
		t.Fatalf("expected the destroy to save once after the apply, got %d saves", len(api.saves))
	}
	requireSaveWithoutPrerequisites(t, api.latestSave(t))
}

func TestConfigPrerequisites_refusedSaveNamesThePrerequisiteConfig(t *testing.T) {
	const refusal = "The config new-checkout is not available to client SDKs, and this config is"
	api := &expressPayAPI{refusalOfSaves: `{"errors":[{"name":"prerequisites.0.configId","message":"` + refusal + `"}]}`}
	protocol := targetingRulesProtocol(t, api)
	configuration := expressPayBehindNewCheckout(t, protocol)
	planned := protocol.plan(t, protocol.absent(t), configuration)

	applied, err := protocol.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: protocol.typeName, PriorState: protocol.absent(t), Config: configuration, PlannedState: planned.PlannedState,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(applied.Diagnostics) != 1 || !strings.Contains(applied.Diagnostics[0].Detail, refusal) {
		t.Fatalf("expected one error saying %q, got %v", refusal, applied.Diagnostics)
	}
}

func TestConfigPrerequisites_destroyingAPrerequisiteConfigListsItsDependentConfigs(t *testing.T) {
	api := &expressPayAPI{refusalOfDeletion: `{"error":"The config is a prerequisite of 1 config","code":"CONFIG_IN_USE",` +
		`"refusedChange":{"change":"archive"},"usages":[{"configId":"4c3f8d0b-5e6a-4f7b-9c8d-9e0f1a2b3c4d",` +
		`"configKey":"one-tap-pay","environmentIds":["` + storefrontProductionID + `"]}]}`}
	server := httptest.NewServer(api)
	t.Cleanup(server.Close)
	protocol := newResourceProtocol(t, "configdirector_config", server.URL, "prerequisites-test-token")

	diagnostics := protocol.destroy(t, protocol.config(t, map[string]tftypes.Value{
		"project_id": tftypes.NewValue(tftypes.String, storefrontProjectID),
		"key":        tftypes.NewValue(tftypes.String, "express-pay"),
	}))

	if len(diagnostics) != 1 || !strings.Contains(diagnostics[0].Detail, "CONFIG_IN_USE") || !strings.Contains(diagnostics[0].Detail, "one-tap-pay") {
		t.Fatalf("expected one CONFIG_IN_USE error listing one-tap-pay, got %v", diagnostics)
	}
}

func TestConfigPrerequisites_unknownOperatorFailsValidation(t *testing.T) {
	protocol := targetingRulesProtocol(t, &expressPayAPI{})
	configuration := expressPayTargetingRulesWithPrerequisites(
		t, protocol,
		prerequisitesOf(t, protocol, prerequisiteOnNewCheckout(t, protocol, "equals", "true")),
		tftypes.NewValue(tftypes.String, "false"),
	)

	validated, err := protocol.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: protocol.typeName, Config: configuration,
	})
	if err != nil {
		t.Fatal(err)
	}

	if attribute := firstErrorAttribute(t, validated.Diagnostics); attribute != "prerequisites" {
		t.Fatalf("expected the error on prerequisites, got it on %s", attribute)
	}
}

func booleanFlagResource(resourceName, key string) string {
	return fmt.Sprintf(`
resource "configdirector_config" %q {
  project_id    = configdirector_project.test.id
  key           = %q
  role          = "flag"
  type          = "boolean"
  initial_value = false
}
`, resourceName, key)
}

func checkoutFlagsConfiguration(p testAccProject) string {
	return p.config("test") + booleanFlagResource("new_checkout", "new-checkout") + booleanFlagResource("express_pay", "express-pay")
}

const expressPayWithoutPrerequisites = `
resource "configdirector_config_targeting_rules" "express_pay" {
  project_id       = configdirector_project.test.id
  config_key       = configdirector_config.express_pay.key
  environment_slug = "production"
  default_value    = "true"
}
`

const expressPayRequiringNewCheckout = `
resource "configdirector_config_targeting_rules" "express_pay" {
  project_id       = configdirector_project.test.id
  config_key       = configdirector_config.express_pay.key
  environment_slug = "production"
  default_value    = "true"

  prerequisites = [
    {
      config_id     = configdirector_config.new_checkout.id
      operator      = "is one of"
      target_values = [true]
    }
  ]
  prerequisites_not_met_value = false
}
`

const newCheckoutRequiringExpressPay = `
resource "configdirector_config_targeting_rules" "new_checkout" {
  project_id       = configdirector_project.test.id
  config_key       = configdirector_config.new_checkout.key
  environment_slug = "production"
  default_value    = "false"

  prerequisites = [
    {
      config_id     = configdirector_config.express_pay.id
      operator      = "is one of"
      target_values = [true]
    }
  ]
  prerequisites_not_met_value = false
}
`

type checkoutFlagIDs struct {
	projectID     string
	newCheckoutID string
	productionID  string
}

func checkoutFlagIDsIn(s *terraform.State) (checkoutFlagIDs, error) {
	newCheckout, inState := s.RootModule().Resources["configdirector_config.new_checkout"]
	if !inState {
		return checkoutFlagIDs{}, fmt.Errorf("configdirector_config.new_checkout is not in the state")
	}
	projectID := newCheckout.Primary.Attributes["project_id"]
	environments, err := testAccClient().ListEnvironments(context.Background(), projectID)
	if err != nil {
		return checkoutFlagIDs{}, err
	}
	for _, environment := range environments {
		if environment.Slug == "production" {
			return checkoutFlagIDs{projectID: projectID, newCheckoutID: newCheckout.Primary.ID, productionID: environment.ID}, nil
		}
	}
	return checkoutFlagIDs{}, fmt.Errorf("the project %s has no production environment", projectID)
}

func expressPayInProduction(s *terraform.State) (checkoutFlagIDs, client.ConfigTarget, error) {
	ids, err := checkoutFlagIDsIn(s)
	if err != nil {
		return checkoutFlagIDs{}, client.ConfigTarget{}, err
	}
	config, err := testAccClient().GetConfig(context.Background(), ids.projectID, "express-pay")
	if err != nil {
		return checkoutFlagIDs{}, client.ConfigTarget{}, err
	}
	for _, target := range config.Targets {
		if target.Environment.ID == ids.productionID {
			return ids, target, nil
		}
	}
	return checkoutFlagIDs{}, client.ConfigTarget{}, fmt.Errorf("express-pay has no targeting rules in production")
}

func checkExpressPayRequiresNewCheckout(s *terraform.State) error {
	ids, target, err := expressPayInProduction(s)
	if err != nil {
		return err
	}
	expected := []client.Prerequisite{{ConfigID: ids.newCheckoutID, Operator: "is one of", TargetValues: []string{"true"}}}
	if !reflect.DeepEqual(target.Prerequisites, expected) {
		return fmt.Errorf("expected the prerequisites %+v, the API holds %+v", expected, target.Prerequisites)
	}
	if savedText(target.PrerequisitesNotMetValue) != "false" {
		return fmt.Errorf("expected the not-met value false, the API holds %q", savedText(target.PrerequisitesNotMetValue))
	}
	return nil
}

func checkExpressPayHasNoPrerequisites(s *terraform.State) error {
	_, target, err := expressPayInProduction(s)
	if err != nil {
		return err
	}
	if len(target.Prerequisites) != 0 || target.PrerequisitesNotMetValue != nil {
		return fmt.Errorf("expected no prerequisites and no not-met value, the API holds %+v and %q", target.Prerequisites, savedText(target.PrerequisitesNotMetValue))
	}
	return nil
}

func requireNewCheckoutForExpressPayOutsideTerraform(t *testing.T, ids checkoutFlagIDs) {
	t.Helper()

	notMetValue := "false"
	if err := testAccClient().UpdateConfigTargets(context.Background(), ids.projectID, "express-pay", client.UpdateConfigTargetsRequest{
		EnvironmentID:            ids.productionID,
		DefaultValue:             "true",
		Rules:                    []any{},
		Prerequisites:            []client.Prerequisite{{ConfigID: ids.newCheckoutID, Operator: "is one of", TargetValues: []string{"true"}}},
		PrerequisitesNotMetValue: &notMetValue,
	}); err != nil {
		t.Fatalf("adding the prerequisite outside Terraform: %s", err)
	}
}

func TestAccConfigTargetingRulesResource_savesPrerequisitesAndPlansNoChange(t *testing.T) {
	p := newTestAccProject(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p) + expressPayRequiringNewCheckout,
				Check:  checkExpressPayRequiresNewCheckout,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestAccConfigTargetingRulesResource_removesPrerequisitesLeftOut(t *testing.T) {
	p := newTestAccProject(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p) + expressPayRequiringNewCheckout,
				Check:  checkExpressPayRequiresNewCheckout,
			},
			{
				Config: checkoutFlagsConfiguration(p) + expressPayWithoutPrerequisites,
				Check:  checkExpressPayHasNoPrerequisites,
			},
		},
	})
}

func TestAccConfigTargetingRulesResource_plansToRemoveAPrerequisiteAddedElsewhere(t *testing.T) {
	p := newTestAccProject(t)
	var ids checkoutFlagIDs

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p) + expressPayWithoutPrerequisites,
				Check: func(s *terraform.State) (err error) {
					ids, err = checkoutFlagIDsIn(s)
					return err
				},
			},
			{
				PreConfig:          func() { requireNewCheckoutForExpressPayOutsideTerraform(t, ids) },
				RefreshState:       true,
				ExpectNonEmptyPlan: true,
				RefreshPlanChecks: resource.RefreshPlanChecks{
					PostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("configdirector_config_targeting_rules.express_pay", plancheck.ResourceActionUpdate),
					},
				},
			},
			{
				Config: checkoutFlagsConfiguration(p) + expressPayWithoutPrerequisites,
				Check:  checkExpressPayHasNoPrerequisites,
			},
		},
	})
}

func TestAccConfigTargetingRulesResource_dependencyLoopFailsTheApply(t *testing.T) {
	p := newTestAccProject(t)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p) + expressPayRequiringNewCheckout,
			},
			{
				Config:      checkoutFlagsConfiguration(p) + expressPayRequiringNewCheckout + newCheckoutRequiringExpressPay,
				ExpectError: regexp.MustCompile(`The\s+config\s+express-pay\s+already\s+depends\s+on\s+this\s+config[\s\S]*dependency\s+loop`),
			},
		},
	})
}

func TestAccConfigResource_destroyingAPrerequisiteConfigListsItsDependentConfigs(t *testing.T) {
	p := newTestAccProject(t)
	var ids checkoutFlagIDs

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p),
				Check: func(s *terraform.State) (err error) {
					ids, err = checkoutFlagIDsIn(s)
					return err
				},
			},
			{
				PreConfig:   func() { requireNewCheckoutForExpressPayOutsideTerraform(t, ids) },
				Config:      p.config("test") + booleanFlagResource("express_pay", "express-pay"),
				ExpectError: regexp.MustCompile(`CONFIG_IN_USE[\s\S]*express-pay`),
			},
			{
				Config: checkoutFlagsConfiguration(p) + expressPayWithoutPrerequisites,
				Check:  checkExpressPayHasNoPrerequisites,
			},
		},
	})
}

func TestAccConfigTargetingRulesResource_destroysBothConfigsOfAPrerequisiteInOneApply(t *testing.T) {
	p := newTestAccProject(t)
	var ids checkoutFlagIDs

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p) + expressPayRequiringNewCheckout,
				Check: func(s *terraform.State) (err error) {
					ids, err = checkoutFlagIDsIn(s)
					return err
				},
			},
			{
				Config: p.config("test"),
				Check: func(*terraform.State) error {
					configs, err := testAccClient().ListConfigs(context.Background(), ids.projectID)
					if err != nil {
						return err
					}
					if len(configs) != 0 {
						return fmt.Errorf("expected both configs to be gone, the project still holds %d", len(configs))
					}
					return nil
				},
			},
		},
	})
}

func TestAccConfigResource_destroysAFormerPrerequisiteConfigInTheNextApply(t *testing.T) {
	p := newTestAccProject(t)
	var ids checkoutFlagIDs

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: checkoutFlagsConfiguration(p) + expressPayRequiringNewCheckout,
				Check: func(s *terraform.State) (err error) {
					ids, err = checkoutFlagIDsIn(s)
					return err
				},
			},
			{
				Config: checkoutFlagsConfiguration(p) + expressPayWithoutPrerequisites,
			},
			{
				Config: p.config("test") + booleanFlagResource("express_pay", "express-pay") + expressPayWithoutPrerequisites,
				Check: func(*terraform.State) error {
					configs, err := testAccClient().ListConfigs(context.Background(), ids.projectID)
					if err != nil {
						return err
					}
					if len(configs) != 1 || configs[0].Key != "express-pay" {
						return fmt.Errorf("expected only express-pay to be left, the project holds %d configs", len(configs))
					}
					return nil
				},
			},
		},
	})
}
