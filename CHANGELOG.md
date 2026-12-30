# Changelog

All notable changes to the ConfigDirector Terraform provider are documented here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.14.0] - 2026-12-30

### Added

- `configdirector_config_targeting_rules` takes `prerequisites` and `prerequisites_not_met_value`, so a config can depend on what other configs of its project serve in the same environment. Each prerequisite has a `config_id`, an `operator` of `is one of` or `is NOT one of`, and `target_values`, such as `{ config_id = configdirector_config.new_checkout.id, operator = "is one of", target_values = [true] }`. A context that does not meet every prerequisite is served `prerequisites_not_met_value`, and no rule runs for it. The two go together: ConfigDirector refuses one without the other. Prerequisites added, changed or removed outside Terraform show in the next plan, unlike `rules`, and an import reads them. A prerequisite that ConfigDirector refuses, such as one that makes two configs depend on each other, fails the apply with its reason. Destroying the resource removes the environment's prerequisites along with its rules, and destroying a config that is still a prerequisite of others fails and lists them. To delete such a config and keep the configs that depend on it, remove the prerequisites in one apply and the config in the next.

### Changed

- The plan for `configdirector_config_targeting_rules` shows prerequisites that were set outside Terraform and that your configuration leaves out as about to be removed. To keep them, add them to your configuration before you apply. Versions 0.13.0 and earlier do not know about prerequisites: when they apply a change to a config's targeting rules, they remove the prerequisites and the not-met value of that environment, and the plan does not show it. Upgrade before you use prerequisites.

## [0.13.0] - 2026-12-01

### Changed

- An apply that changes `url`, `host` or `endpoint_url` on `configdirector_integration` sends the integration's credentials from your configuration along with the new destination, as it already did when a credential changed. ConfigDirector will soon refuse an update that moves an analytics integration to another Grafana URL, self-hosted PostHog host or endpoint URL without its credentials, so that saved credentials never reach a host they were not entered for; from this version on, such an apply keeps working. Changing `data_center`, `data_residency` or `site` still leaves the saved credentials as they are.

## [0.12.0] - 2026-11-24

### Changed

- When ConfigDirector answers that a request rate limit was reached, the provider waits the seconds the answer names and sends the request again, so a large plan or apply pauses instead of stopping partway. ConfigDirector accepts up to 1,200 Admin API requests per minute from one organization and 3,000 from one client address. A refused request changes nothing, so creates are sent again too. One request waits at most three times; if ConfigDirector still refuses it, the run fails with "ConfigDirector kept refusing the request after three waits." followed by ConfigDirector's message. Before, the first refusal failed the run with `configdirector API returned status 429`.

## [0.11.0] - 2026-11-17

### Added

- `configdirector_integration` manages a Slack integration, which posts a message to one Slack channel for each change and alert it selects. Set `kind = "slack"` and `settings.webhook_url` to the incoming webhook URL Slack created for the channel. The URL is sensitive like the analytics keys, so no plan shows it, and ConfigDirector never returns it: Terraform keeps the one from your configuration, changing it saves the new URL on the next apply, replacing it in the dashboard goes unnoticed, and the first apply after an import saves the one in your configuration. `settings.message_prefix` opens each message, such as `@here`, and `settings.post_resolved_alerts` says whether an alert that resolves gets one line in the channel. `event_types`, `alert_kinds` and `minimum_priority` choose what the integration posts. Left out, they take what a new Slack integration starts with: config and targeting rule changes, the application request alerts at High and above, one line when an alert resolves, and no message prefix. Removing one from the configuration returns it to that. A Slack attribute on an analytics kind fails the plan, such as "minimum_priority does not apply to the amplitude kind. Remove it.", and so does an analytics setting on Slack, `endpoint_url` included. An organization can have up to 20 Slack integrations besides its 10 analytics integrations.

## [0.10.0] - 2026-11-14

### Added

- `configdirector_metric` manages ratio, funnel and retention metrics. Set one of `ratio`, `funnel` or `retention` in place of `event_name`. A `ratio` divides one total by another, such as revenue per order: its `numerator` and `denominator` each take an `event_name`, `adds` set to `events` or `value`, an optional `filter` and, on a side that adds `value`, an optional `value_field`. A `funnel` gives the share of exposed contexts that reached the last of its 2 to 5 `steps`, each an `event_name` with an optional `filter`, in the order the configuration gives them. A `retention` gives the share of contexts that reported its `event_name`, with an optional `filter`, between a `first_day` and a `last_day` after their exposure, from 1 to 90. These metrics leave `kinds` out, and the plan and state show their one kind, such as `["funnel"]`. Changing a definition replaces the metric, reordering a funnel's steps included, which fails while an experiment it is attached to has an open run: stop the run first. A definition that ConfigDirector would refuse fails the plan, such as two definitions, a definition beside `event_name`, `filter`, `value_field` or `kinds`, a funnel with fewer than 2 or more than 5 steps or a step that repeats an earlier one, a retention day outside 1 to 90 or a last day before the first, or a `value_field` on a side that adds `events`. Import one with `<project_id_or_slug>/<metric_id>`.
- `primary_kind` on `configdirector_config` takes `ratio`, `funnel` and `retention`, so a metric of those kinds can decide an experiment.

### Changed

- `event_name` and `kinds` on `configdirector_metric` are optional: a metric with an `event_name` still needs `kinds`, and a metric with neither an `event_name` nor a definition fails the plan with "A metric needs an event_name, a ratio, a funnel or a retention." Configurations written for 0.9.0 plan no change.
- An import by `<project_id_or_slug>/<event_name>` that finds no metric now adds "A ratio, funnel or retention metric is imported by its id.", since an import by event name finds only metrics of one event name.

## [0.9.0] - 2026-11-12

### Added

- `configdirector_metric` takes a `filter` and a `value_field`, so a project can have several metrics on one event name. A metric with a `filter` counts only the events whose details match every condition, up to 5: each has a `field`, a JSON pointer into the event's details such as `/plan`, a `target_type` of `text`, `number` or `boolean`, an `operator` for that type, and its `target_values`. A `value_field` sums a number from the event's details in place of the event's value, and needs `value-per-context` among `kinds`. A metric with a filter or a value field counts the events reported from the moment it is attached to an experiment. A metric keeps both, so changing, adding or removing a condition or the value field replaces the metric, which fails while an experiment it is attached to has an open run: stop the run first. A condition or a value field that ConfigDirector would refuse, such as a sixth condition, an operator of another target type or a value field without `value-per-context`, fails the plan.
- Import a metric by its id with `<project_id_or_slug>/<metric_id>`.

### Changed

- Importing a metric with `<project_id_or_slug>/<event_name>` fails when several metrics share the event name, and the error lists each one's id with its filter and value field, such as `checkout_completed · /plan is one of [team] · value from /items`. Before, the import took one of them. A part after the slash that is a UUID is now read as a metric id.

## [0.8.0] - 2026-11-10

### Added

- `configdirector_metric` manages a metric, what an experiment measures: one tracked event name per project, with its `direction`, the `kinds` its results report and an optional `description`, which leaving out removes. Changing `event_name` replaces the metric, and the experiments that reference it attach the new one in the same apply. Destroying or replacing a metric fails with ConfigDirector's message while an experiment it is attached to has an open run: stop or ship the run first. To remove such a metric, you can also detach it in one apply and remove it in the next. Import a metric with `<project_id_or_slug>/<event_name>`; only the first slash separates the project from the event name. The API token needs `metrics:read`, `metrics:create`, `metrics:update` and `metrics:delete`.
- `configdirector_config` takes `metrics` and `hypothesis` on an experiment. Each metric in `metrics` has a `metric_id`, a `role` of `primary`, `secondary` or `guardrail`, and, on the primary metric, the `primary_kind` that decides the experiment. Leaving `metrics` out keeps the metrics attached in the dashboard, and `metrics = []` detaches them all. Leaving `hypothesis` out keeps the current one, and `hypothesis = ""` removes it. A metric or a hypothesis on a config that is not an experiment fails the plan with "Only an experiment can have metrics." or "Only an experiment can have a hypothesis." An experiment created with metrics gets them in a second request, so its audit log shows the creation and then a settings change; if attaching fails, the apply fails and the next apply replaces the new experiment. Changing an experiment's metrics or hypothesis needs `config-settings:update`.

## [0.7.0] - 2026-11-08

### Added

- `configdirector_integration` manages an integration with Amplitude, Mixpanel, Datadog, Grafana or PostHog, which marks experiment runs on the tool's charts, from Terraform or OpenTofu. Set its `kind`, the `settings` that kind needs, including the optional `endpoint_url`, whether it is `enabled`, and its project, environment and tag filters. Keys, tokens and secrets are sensitive, so no plan shows them. Leaving out a setting the kind needs, or leaving it blank, fails the plan with a message saying what is missing, such as "The API key is required", and a setting another kind uses fails the plan too. ConfigDirector never returns a key, token or secret, so changing one in the configuration saves all of the integration's credentials on the next apply, and replacing one in the dashboard goes unnoticed. Changing `kind` replaces the integration, which deletes its delivery log. Import an integration by its ID; an import reads everything except the keys, tokens and secrets, so the first apply after it saves the ones in your configuration. The API token needs `integrations:manage`.

### Changed

- A `configdirector_webhook` that leaves out `event_types` now receives every change event type, including the four `experiment_run.*` types, the same default as the API and the dashboard. The next plan for such a webhook shows `event_types` gaining those four. A webhook that lists its `event_types` keeps that list.

## [0.6.3] - 2026-11-03

### Fixed

- A plan or apply no longer fails the first time the network drops a connection to ConfigDirector, as in `read: connection reset by peer`. When a connection cannot be opened, the provider tries again up to twice, half a second and then a second later. When the network breaks a connection after a request went out, it tries again only for requests that read, replace or delete; the others, such as creating a project, still fail, because ConfigDirector may already have received them.

## [0.6.2] - 2026-11-02

### Fixed

- A `configdirector_config` experiment, such as an `integer`, `float` or `boolean` one, now applies and refreshes without errors when its `variations` values are written as numbers or booleans, such as `value = 10` or `value = true`. ConfigDirector stores every variation value as text, and the apply used to fail with "Provider produced inconsistent result after apply". Terraform now keeps each value as you wrote it, as long as the value in ConfigDirector stays the same; a value changed outside Terraform still shows up in the next plan. A boolean experiment's `variations` still have to be the two ConfigDirector creates, `{ name = "Enabled", value = true }` and `{ name = "Disabled", value = false }`, in that order. Importing an experiment stores its values as text, such as `"10"`, so the first plan after the import shows them changing to the numbers or booleans in your configuration.

## [0.6.1] - 2026-11-02

### Added

- `configdirector_project` and `configdirector_environment` read `deletion_protection`, which says whether deletion protection is on. It is turned on and off in the ConfigDirector dashboard, so Terraform only reads it and never plans a change to it. While it is on, destroying the project or environment fails with an error that says where to turn it off, and so does destroying a project with a protected environment. Add `lifecycle { prevent_destroy = true }` to a protected project or environment to keep Terraform from planning its destroy. The `configdirector_project`, `configdirector_projects`, `configdirector_environment` and `configdirector_environments` data sources read it too, as does each environment in a project's `environments`.

## [0.6.0] - 2026-11-01

### Changed

- `configdirector_config` no longer requires `lifetime`. The role decides it for a flag, an experiment (both temporary) and a kill switch (permanent), so leave it out for those: the plan shows the lifetime the role decides. A lifetime that contradicts the role, such as a `kill-switch` with `lifetime = "temporary"`, now fails the plan with "A kill switch is always permanent." instead of failing the apply. A config with the `config` role still needs a lifetime when it is created, and the plan fails without one; leaving it out later keeps the lifetime it has.
- Changing a `configdirector_config` from `role = "flag"` to `"kill-switch"`, or back, updates the config in place, and with `lifetime` left out the plan shows the new lifetime. Any other role change now fails the plan, because ConfigDirector allows no other role change; before, it failed the apply.

## [0.5.0] - 2026-10-28

### Added

- `configdirector_webhook` manages a webhook with Terraform or OpenTofu: its name, `https://` URL, custom `headers`, whether it is `enabled`, its project, environment and tag filters, and the `event_types` and `alert_kinds` it receives. A webhook that leaves out `event_types` receives every change event type, `event_types = []` receives none, and one that leaves out `alert_kinds` receives no alert events. The signing `secret` is a sensitive read-only attribute to pass to your receiver; no plan shows it, and it stays the same across updates. `headers` is sensitive too. Because ConfigDirector never returns header values, a header added or removed outside Terraform shows up in the next plan, but a value changed there does not. Import a webhook by its ID; the first apply after an import writes the header values the configuration declares. The API token needs `webhooks:manage`.
