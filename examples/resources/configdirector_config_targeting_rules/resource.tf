terraform {
  required_providers {
    configdirector = {
      source  = "ConfigDirector/configdirector"
      version = "~> 0.6"
    }
  }
}

provider "configdirector" {}

resource "configdirector_project" "example" {
  name = "Targeting Rules Example"
  slug = "targeting-rules-example"
}

# --- A boolean flag: named-user override in "test", percentage rollout in
#     "production" ---

resource "configdirector_config" "beta_features" {
  project_id    = configdirector_project.example.id
  key           = "beta-features"
  role          = "flag"
  type          = "boolean"
  initial_value = false
}

# In "test", the flag defaults to off, except for a couple of named beta
# testers who always get it on regardless of the default.
resource "configdirector_config_targeting_rules" "beta_features_test" {
  project_id       = configdirector_project.example.id
  config_key       = configdirector_config.beta_features.key
  environment_slug = "test"
  default_value    = "false"

  rules = [
    {
      id     = provider::configdirector::rule_id("beta-features-test-named-testers")
      type   = "conditional"
      order  = 0
      target = "value"
      value  = true
      conditions = [
        {
          id           = provider::configdirector::rule_id("beta-features-test-named-testers-identifier")
          attribute    = "identifier"
          operator     = "is one of"
          targetType   = "text"
          targetValues = ["user-101", "user-202"]
        }
      ]
    }
  ]
}

# A segment is a reusable test of a context, defined once and usable by the
# rules of any config in the project. See the configdirector_segment example
# for the full shape.
resource "configdirector_segment" "internal_users" {
  project_id = configdirector_project.example.id
  key        = "internal-users"
  name       = "Internal users"

  groups = [
    [
      {
        id           = provider::configdirector::rule_id("internal-users-email")
        attribute    = "traits"
        trait        = "/email"
        operator     = "ends with any of"
        targetType   = "text"
        targetValues = ["@example.com"]
      }
    ]
  ]
}

# In "production", internal users always get the flag; everyone else is in a
# 10% rollout. A segment rule is a conditional rule whose condition has
# kind = "segment", an operator of "in" or "not in", and the segment's id.
resource "configdirector_config_targeting_rules" "beta_features_production" {
  project_id       = configdirector_project.example.id
  config_key       = configdirector_config.beta_features.key
  environment_slug = "production"
  default_value    = "false"

  rules = [
    {
      id     = provider::configdirector::rule_id("beta-features-production-internal-users")
      type   = "conditional"
      order  = 0
      target = "value"
      value  = true
      conditions = [
        {
          id        = provider::configdirector::rule_id("beta-features-production-internal-users-segment")
          kind      = "segment"
          operator  = "in"
          segmentId = configdirector_segment.internal_users.id
        }
      ]
    },
    {
      id     = provider::configdirector::rule_id("beta-features-production-rollout")
      type   = "percentage"
      order  = 1
      target = "percentage"
      percentages = [
        {
          id         = provider::configdirector::rule_id("beta-features-production-rollout-on")
          percentage = 10
          value      = true
        },
        {
          id         = provider::configdirector::rule_id("beta-features-production-rollout-off")
          percentage = 90
          value      = false
        },
      ]
    }
  ]
}

# --- A three-way experiment: VIP override plus a percentage split,
#     combined in a single rules list (order matters - the first matching
#     rule wins) ---

resource "configdirector_config" "checkout_button_copy" {
  project_id = configdirector_project.example.id
  key        = "checkout-button-copy"
  role       = "experiment"
  type       = "string"

  variations = [
    { name = "Control", value = "Buy now" },
    { name = "Urgency", value = "Buy now - limited stock" },
    { name = "Friendly", value = "Add to your order" },
  ]

  initial_value = "Buy now"
}

# "test" just uses the plain default - no rules needed here.
resource "configdirector_config_targeting_rules" "checkout_button_copy_test" {
  project_id       = configdirector_project.example.id
  config_key       = configdirector_config.checkout_button_copy.key
  environment_slug = "test"
  default_value    = "Buy now"
}

resource "configdirector_config_targeting_rules" "checkout_button_copy_production" {
  project_id       = configdirector_project.example.id
  config_key       = configdirector_config.checkout_button_copy.key
  environment_slug = "production"
  default_value    = "Buy now"

  rules = [
    {
      # VIP customers always see the friendly copy, regardless of the
      # rollout below. Evaluated first (order = 0).
      id     = provider::configdirector::rule_id("checkout-copy-production-vip")
      type   = "conditional"
      order  = 0
      target = "value"
      value  = "Add to your order"
      conditions = [
        {
          id           = provider::configdirector::rule_id("checkout-copy-production-vip-identifier")
          attribute    = "identifier"
          operator     = "is one of"
          targetType   = "text"
          targetValues = ["user-123", "user-457"]
        }
      ]
    },
    {
      # Everyone else is split across the three variations.
      id     = provider::configdirector::rule_id("checkout-copy-production-rollout")
      type   = "percentage"
      order  = 1
      target = "percentage"
      percentages = [
        {
          id         = provider::configdirector::rule_id("checkout-copy-production-rollout-control")
          percentage = 50
          value      = "Buy now"
        },
        {
          id         = provider::configdirector::rule_id("checkout-copy-production-rollout-urgency")
          percentage = 30
          value      = "Buy now - limited stock"
        },
        {
          id         = provider::configdirector::rule_id("checkout-copy-production-rollout-friendly")
          percentage = 20
          value      = "Add to your order"
        },
      ]
    },
  ]
}

# --- A prerequisite: express-pay is a button that exists only on the new
#     checkout page, so it depends on the new-checkout flag ---

resource "configdirector_config" "new_checkout" {
  project_id    = configdirector_project.example.id
  key           = "new-checkout"
  role          = "flag"
  type          = "boolean"
  initial_value = false
}

resource "configdirector_config" "express_pay" {
  project_id    = configdirector_project.example.id
  key           = "express-pay"
  role          = "flag"
  type          = "boolean"
  initial_value = false
}

# In "production", a context that new-checkout does not serve true is served
# prerequisites_not_met_value, and none of the rules below run for it. The
# others go through the rules: the team plan and internal users get
# express-pay, everyone else gets default_value.
resource "configdirector_config_targeting_rules" "express_pay_production" {
  project_id       = configdirector_project.example.id
  config_key       = configdirector_config.express_pay.key
  environment_slug = "production"
  default_value    = "false"

  prerequisites = [
    {
      config_id     = configdirector_config.new_checkout.id
      operator      = "is one of"
      target_values = [true]
    }
  ]
  prerequisites_not_met_value = "false"

  rules = [
    {
      id     = provider::configdirector::rule_id("express-pay-production-team-plan")
      type   = "conditional"
      order  = 0
      target = "value"
      value  = true
      conditions = [
        {
          id           = provider::configdirector::rule_id("express-pay-production-team-plan-trait")
          attribute    = "traits"
          trait        = "/plan"
          operator     = "is one of"
          targetType   = "text"
          targetValues = ["team"]
        }
      ]
    },
    {
      id     = provider::configdirector::rule_id("express-pay-production-internal-users")
      type   = "conditional"
      order  = 1
      target = "value"
      value  = true
      conditions = [
        {
          id        = provider::configdirector::rule_id("express-pay-production-internal-users-segment")
          kind      = "segment"
          operator  = "in"
          segmentId = configdirector_segment.internal_users.id
        }
      ]
    }
  ]
}
