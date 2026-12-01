# Terraform Provider for ConfigDirector

[![Build and Test](https://github.com/ConfigDirector/terraform-provider-configdirector/actions/workflows/build.yml/badge.svg)](https://github.com/ConfigDirector/terraform-provider-configdirector/actions/workflows/build.yml)
[![Terraform Registry](https://img.shields.io/badge/Terraform%20Registry-ConfigDirector%2Fconfigdirector-844FBA)](https://registry.terraform.io/providers/ConfigDirector/configdirector/latest)
[![License: MPL 2.0](https://img.shields.io/badge/License-MPL%202.0-brightgreen.svg)](LICENSE)

This is the official Terraform provider for [ConfigDirector](https://www.configdirector.com), remote config and
feature flags with typed values, JSON Schema validation, and safe renames of live flags. It manages projects,
environments, configs, segments, metrics, tags, targeting rules, webhooks, and integrations as Terraform resources.

## Requirements

- [Terraform](https://developer.hashicorp.com/terraform/downloads) >= 1.0
- [Go](https://go.dev/doc/install) >= 1.26 (only needed to build the provider locally)

## Using the provider

The provider is published on the [Terraform Registry](https://registry.terraform.io/providers/ConfigDirector/configdirector/latest).
Add it to your configuration and run `terraform init`:

```hcl
terraform {
  required_providers {
    configdirector = {
      source  = "registry.terraform.io/ConfigDirector/configdirector"
      version = "~> 0.6"
    }
  }
}

provider "configdirector" {
  # token defaults to the CONFIGDIRECTOR_TOKEN environment variable,
  # so this block can usually be left empty.
}
```

Generate an organization API token on the **API tokens** page of the ConfigDirector dashboard, then export the
CONFIGDIRECTOR_TOKEN environment variable with the API token. An organization API token keeps your applies working when
the member who generated it changes role or leaves, and the audit log shows the changes as made by the token.

A project with one feature flag looks like this:

```hcl
resource "configdirector_project" "example" {
  name = "Config Example"
  slug = "config-example"
}

resource "configdirector_config" "new_checkout_flow" {
  project_id  = configdirector_project.example.id
  key         = "new-checkout-flow"
  description = "Enables the redesigned checkout flow."
  role        = "flag"
  type        = "boolean"

  initial_value = false
}
```

Full details are in the [official documentation](https://docs.configdirector.com/integrations/terraform).

See the [`examples/`](examples/) directory for a runnable example of every resource, data source, and function this
provider offers, and the [`docs/`](docs/) directory (or the [Registry documentation](https://registry.terraform.io/providers/ConfigDirector/configdirector/latest/docs))
for full schema reference.

## Managing the tag catalog with Terraform or OpenTofu

Use `configdirector_tag` to manage a shared project tag independently of configs:

```hcl
resource "configdirector_tag" "payments" {
  project_id = configdirector_project.example.id
  name       = "Payments / EU & US"
}
```

Renaming `name` updates the existing tag and preserves its ID. Refresh reads by ID, so a remote rename is
detected and reconciliation restores the declared name. Changing `project_id` replaces the tag. A deleted
tag is removed from state and can be recreated; deletion succeeds if the tag is already absent. Deleting a
shared tag also removes its assignments from active and archived configs. Creating a catalog tag does not
assign it to configs or affect evaluation.

Names are trimmed by the API, keep their display casing, and contain 1–50 characters after trimming.
Names can contain spaces and punctuation and are case-insensitively unique within a project. The provider
preserves the declared spelling when the API only trims surrounding whitespace. A duplicate name is an
error; import an existing tag to adopt it.

The API token needs `tags:read`, `tags:create`, `tags:update`, and `tags:delete` for the projects it manages.
Project resources separately require their project scopes. Importing with a project slug also needs
`projects:read` to find that project's ID; importing with a project UUID only needs `tags:read`.

Import uses `<project_id_or_slug>/<tag_name>`. The first `/` separates the project from the name;
everything after it is the literal tag name, including additional slashes. Do not URL-encode the name.
Quote the entire identifier in the shell:

```sh
terraform import configdirector_tag.payments 'tag-catalog-example/Payments / EU & US'
tofu import configdirector_tag.payments 'tag-catalog-example/Payments / EU & US'
```

Both tools can also use the import block shown in the [tag resource reference](docs/resources/tag.md).
Imports resolve the name through the API and save its stable ID. Subsequent reads and renames use that ID.
This resource manages catalog entries; config tag assignments and a standalone tag data source are outside
its scope.

The provider uses the same provider address and resource configuration in OpenTofu. See the
[tag example](examples/resources/configdirector_tag/resource.tf) for a complete configuration.

## Assigning config tags by name

The `tags` attribute on `configdirector_config` is an unordered set of names from the config's project.
Use a managed tag's `.name` to make Terraform or OpenTofu wait for its creation or rename:

```hcl
resource "configdirector_tag" "payments" {
  project_id = configdirector_project.example.id
  name       = "Payments / EU & US"
}

resource "configdirector_config" "checkout" {
  project_id    = configdirector_project.example.id
  key           = "checkout-enabled"
  role          = "flag"
  type          = "boolean"
  initial_value = false
  tags          = [configdirector_tag.payments.name]
}
```

Existing literal names work too, for example `tags = ["Payments / EU & US"]`. The provider resolves names
through the API's authoritative matching rules, including trimming and case equivalence. Spaces, slashes,
and punctuation are literal; do not URL-encode them. Unknown names fail with the name and project in the
diagnostic. Create the catalog entry first; assignments never create tags implicitly. Unknown resource
name references stay unknown during planning and are resolved when their values become available.

| Configuration | Assignment ownership |
| --- | --- |
| Omit `tags`, or set it to `null` | Observe assigned names and preserve remote assignments, including after import and during unrelated updates |
| `tags = []` | Own an empty selection and clear every assignment |
| `tags = ["Payments", "Checkout"]` | Own that selection and correct assignment drift |

Removing `tags` relinquishes assignment ownership without clearing the selection. Omission is determined
from configuration, so names adopted into state never become managed input. Older requests that omit tags
continue preserving assignments. Omitted tags on creation produce an untagged config. A config can have
at most 20 distinct project tags. Equivalent spellings
resolve to the same ID and do not create duplicate assignments. State preserves declared spelling while
the assigned tag IDs are unchanged, so casing and order alone do not produce inconsistent state or repeated drift.
Shared tag deletion removes assignments; a declared name that no longer exists fails on the next write.

Resolving names needs `tags:read`. Config reads need `configs:read`; creating a config, tagged or not,
needs `configs:create`; changing assignments needs `config-settings:update`.
Provider updates also read the config back, so the token needs `configs:read` for that step.
Omitted and empty selections need no catalog lookup. Managing catalog entries separately needs the tag
resource scopes described above. A missing scope is an error; the provider does not silently skip tags.

Import the config using its existing `<project_id_or_slug>/<key>` identifier. Refresh observes its current
assignments. Leave `tags` omitted to preserve them, or declare a set to take ownership. Both
`data.configdirector_config` and each member of `data.configdirector_configs.configs` expose current
assigned names in `tags`, under `configs:read` alone. No standalone tag lookup data source is needed.

These examples work with the same provider address in Terraform and OpenTofu.

## Measuring experiments with metrics

Use `configdirector_metric` to define what an experiment measures: a tracked event name, whether a higher or a lower
number is better, and the kinds its results report. A metric can also count only the events whose details match a
`filter`, and sum a `value_field` from the details in place of the event's value, so one event name can have several
metrics. In place of `event_name`, a metric can be a `ratio` of two totals, a `funnel` of 2 to 5 ordered steps, or a
`retention` between a first and a last day after exposure. Attach metrics to an experiment with `metrics` on
`configdirector_config`, and write what the team expects in `hypothesis`:

```hcl
resource "configdirector_metric" "checkout_completed" {
  project_id = configdirector_project.example.id
  event_name = "checkout_completed"
  direction  = "higher-is-better"
  kinds      = ["conversion", "value-per-context"]
}

resource "configdirector_metric" "team_checkout_items" {
  project_id = configdirector_project.example.id
  event_name = "checkout_completed"
  filter = [
    { field = "/plan", target_type = "text", operator = "is one of", target_values = ["team", "enterprise"] },
  ]
  value_field = "/items"
  direction   = "higher-is-better"
  kinds       = ["value-per-context"]
}

resource "configdirector_metric" "cart_to_purchase" {
  project_id = configdirector_project.example.id
  funnel = {
    steps = [
      { event_name = "cart_viewed" },
      { event_name = "checkout_completed" },
    ]
  }
  direction = "higher-is-better"
}

resource "configdirector_config" "checkout_button_copy" {
  project_id    = configdirector_project.example.id
  key           = "checkout-button-copy"
  role          = "experiment"
  type          = "string"
  hypothesis    = "Urgent copy gets more customers to check out."
  initial_value = "Buy now"
  variations = [
    { name = "Control", value = "Buy now" },
    { name = "Urgency", value = "Buy now - limited stock" },
  ]
  metrics = [
    { metric_id = configdirector_metric.checkout_completed.id, role = "primary", primary_kind = "conversion" },
    { metric_id = configdirector_metric.team_checkout_items.id, role = "secondary" },
    { metric_id = configdirector_metric.cart_to_purchase.id, role = "secondary" },
  ]
}
```

Each condition in `filter` reads a detail field with a JSON pointer, such as `/plan`, and compares it as `text`
(`is one of`, `is NOT one of`), a `number` (`=`, `!=`, `>`, `>=`, `<`, `<=`) or a `boolean` (`equals`). An event counts
when it matches every condition, up to 5. A metric with a `value_field` reports `value-per-context`, and a metric with a
filter or a value field counts the events reported from the moment it is attached to an experiment. A condition or a
value field that ConfigDirector would refuse fails the plan.

A `ratio` has a `numerator` and a `denominator`, each an `event_name` that `adds` its `events` or its `value`, with its
own `filter` and, on a side that adds `value`, a `value_field`. A `funnel` has 2 to 5 `steps` in the order a context
reaches them, each an `event_name` with its own `filter`. A `retention` has an `event_name`, a `filter`, a `first_day`
and a `last_day`, from 1 to 90. These metrics leave `kinds` out and report their own kind, `ratio`, `funnel` or
`retention`, which is also the `primary_kind` an experiment decides on with one of them. They count the events reported
from the moment they are attached to an experiment.

Each metric in `metrics` has a `role`: one `primary` metric with the `primary_kind` that decides the experiment, and
the rest `secondary` or `guardrail`, up to 10 in all. Leave `metrics` out to keep the metrics attached in the
dashboard, or set `metrics = []` to detach them all. Leaving `hypothesis` out keeps the current one, and
`hypothesis = ""` removes it. Only an experiment has metrics or a hypothesis, so a metric or a hypothesis on another
role fails the plan. An experiment created with metrics gets them in a second request; if that request fails, the next apply
replaces the new experiment.

Changing a metric's `event_name`, `filter`, `value_field`, `ratio`, `funnel` or `retention` replaces it, reordering a
funnel's steps included, and the experiments that reference it attach the new one in the same apply. Destroying a metric fails while an experiment it is attached to has an open run, and so
does replacing it: stop or ship the run first. To remove such a metric, you can also detach it in one apply and remove
it in the next. Import a metric with `<project_id_or_slug>/<metric_id>`, or with `<project_id_or_slug>/<event_name>`
while the event name has one metric; when several metrics share it, the import fails and lists their ids. A ratio,
funnel or retention metric is imported by its id.
The API token needs `metrics:read`, `metrics:create`, `metrics:update` and `metrics:delete`, and changing an
experiment's metrics or hypothesis needs `config-settings:update`. See the
[metric resource reference](docs/resources/metric.md) and
[experiments](https://docs.configdirector.com/getting-started/experiments).

## Managing webhooks with Terraform or OpenTofu

Use `configdirector_webhook` to send a signed HTTPS request to your own URL whenever something changes in the
organization or an alert is raised or resolved. Pass its sensitive `secret` to the receiver so it can verify each
request:

```hcl
resource "configdirector_webhook" "ci" {
  name        = "CI pipeline"
  url         = "https://example.com/configdirector-webhooks"
  project_ids = [configdirector_project.example.id]
  headers = {
    Authorization = "Bearer ${var.ci_token}"
  }
}

module "ci_receiver" {
  source         = "./ci-receiver"
  signing_secret = configdirector_webhook.ci.secret
}
```

A webhook receives every change event type unless `event_types` lists some, and no alert events unless
`alert_kinds` lists some. Set `event_types = []` for a webhook that receives only alert events. Empty
`project_ids`, `environment_ids`, and `tag_ids` filters let everything through.

ConfigDirector never returns header values, so Terraform notices a header added or removed outside Terraform
but not a value changed there. Import uses the webhook's ID; the first apply after an import writes the header
values the configuration declares. The secret stays the same across updates, and a rotation in the dashboard
reaches the state on the next refresh. The API token needs `webhooks:manage`, which only owners and admins can
grant. See the [webhook resource reference](docs/resources/webhook.md) and
[what a webhook sends](https://docs.configdirector.com/integrations/webhooks).

## Managing analytics integrations with Terraform or OpenTofu

Use `configdirector_integration` to mark experiment runs on the charts of Amplitude, Mixpanel, Datadog, Grafana or
PostHog. Set `kind` to the tool and fill in the `settings` that kind needs:

```hcl
resource "configdirector_integration" "amplitude" {
  name = "Amplitude"
  kind = "amplitude"
  settings = {
    data_center = "us"
    api_key     = var.amplitude_api_key
    secret_key  = var.amplitude_secret_key
  }
  project_ids = [configdirector_project.example.id]
}
```

A setting the kind needs that is missing fails the plan, and so does a setting another kind uses. ConfigDirector never
returns a key, token or secret, so they are sensitive and Terraform keeps the values from your configuration: changing
one saves all of the integration's credentials on the next apply, and replacing one in the dashboard goes unnoticed.
Changing `url`, `host` or `endpoint_url` saves them too, so saved credentials never reach a host they were not entered
for. Changing any other setting leaves them as saved. Changing `kind` replaces the integration, which deletes its
delivery log. Import uses the integration's ID; an import reads everything except the keys, tokens and secrets, so the
first apply after it saves the ones in your configuration. The API token
needs `integrations:manage`, which only owners and admins can grant. See the
[integration resource reference](docs/resources/integration.md) and
[what each tool needs](https://docs.configdirector.com/integrations/analytics).

## Posting changes and alerts to Slack with Terraform or OpenTofu

Use `configdirector_integration` with `kind = "slack"` to post changes and alerts to one Slack channel. Set
`settings.webhook_url` to the incoming webhook URL Slack created for the channel, from a sensitive variable:

```hcl
resource "configdirector_integration" "incidents" {
  name = "#incidents"
  kind = "slack"
  settings = {
    webhook_url    = var.slack_incidents_webhook_url
    message_prefix = "@here"
  }
  event_types = []
  alert_kinds = [
    "default-value-served-too-often",
    "experiment-guardrail-worse",
    "integration-disabled",
    "webhook-disabled",
  ]
  minimum_priority = "critical"
}
```

Left out, `event_types`, `alert_kinds`, `minimum_priority` and `settings.post_resolved_alerts` take what a new Slack
integration starts with: config and targeting rule changes, the application request alerts at High and above, and one
line when an alert resolves. Removing one from your configuration returns it to that, and leaving out `message_prefix`
posts messages without one. These attributes fail the plan on an analytics kind, as an analytics setting does on Slack.
ConfigDirector never returns the webhook URL, so Terraform keeps the one from your configuration, marked sensitive:
changing it saves the new URL on the next apply, and replacing it in the dashboard goes unnoticed. An import reads
everything except the URL, so the first apply after it saves the one in your configuration. An organization can have
up to 20 Slack integrations.

## Developing the provider

```sh
git clone git@github.com:ConfigDirector/terraform-provider-configdirector.git
cd terraform-provider-configdirector
make build
make vet
```

Acceptance tests run against a real ConfigDirector API, creating and destroying test resources. They are
gated behind `TF_ACC`. Tag catalog tests call framework lifecycle/import methods, and config tag tests use
the framework's public provider protocol, including lifecycle/import and data-source reads. Neither invokes
Terraform CLI plan/apply. Local validation and unknown-reference tests run without an API token. Local
permission tests use HTTP stubs to deny catalog access, verify required-scope diagnostics, and check
omitted versus empty assignment requests through the same public provider protocol.

To run the tag API tests, set `CONFIGDIRECTOR_TOKEN` with the tag and project scopes above:

```sh
TF_ACC=1 go test ./internal/provider -run '^TestAccTagResource_' -count=1 -v
TF_ACC=1 go test ./internal/provider -run '^TestAccConfigTags_' -count=1 -v
```

Webhook tests use the framework's public provider protocol too, without the Terraform CLI. Their local tests run
against an HTTP stub of the Admin API. The API tests create webhooks named `tf-acc-...`, aimed at a path that
answers 404 on the API host they test, and need a token with `webhooks:manage` and the project scopes:

```sh
TF_ACC=1 go test ./internal/provider -run '^TestAccWebhookResource_' -count=1 -v
```

Integration tests use the same public provider protocol. Their local tests run against an HTTP stub of the Admin API.
The API tests create Amplitude, Grafana and Slack integrations named `tf-acc-...` with made-up credentials and webhook
URLs, and need a token with `integrations:manage`. The Grafana and Slack integrations are disabled, so nothing is posted
to them:

```sh
TF_ACC=1 go test ./internal/provider -run '^TestAccIntegrationResource_' -count=1 -v
```

Deletion protection tests import, plan and destroy a protected project and environment against an HTTP stub of the
Admin API through the same public provider protocol, because only the dashboard turns protection on. The project and
environment acceptance tests check that what Terraform creates reads `deletion_protection = false`.

Config tag operations hold temporary name arrays and ID maps bounded by the number and total byte length
of declared spellings, then release them when the operation returns. Resource private state stores those
spellings grouped under at most 20 accepted tag IDs; equivalent names can share an ID, so the spelling
bound is the configured selection's size. Each successful write replaces it, an omitted selection on a
write clears it, and deleting the resource removes it. No process cache accumulates tag names.

The existing acceptance harness for other resources invokes Terraform plan/apply, so do not run it where
those commands are prohibited. Where permitted, set `CONFIGDIRECTOR_TOKEN` and run:

```sh
export CONFIGDIRECTOR_TOKEN=<your api token>
make test_integration
```

Regenerate documentation after changing a resource/data source schema or an example under `examples/`:

```sh
make docs
```

See [`examples/README.md`](examples/README.md) for how to run the examples against a locally-built binary via dev
overrides, instead of the published release.

## Releasing

Releases are cut by pushing a `v*` tag (e.g. `v0.2.0`). The [release workflow](.github/workflows/release.yml) runs
the full build-and-test suite as a gate, then builds, signs, and publishes the release via
[GoReleaser](https://goreleaser.com), which the Terraform Registry picks up automatically.

## Getting Help

- [Ask a question in Discussions](https://github.com/orgs/ConfigDirector/discussions)
- [Contact support](https://www.configdirector.com/support)

## License

[Mozilla Public License 2.0](LICENSE)
