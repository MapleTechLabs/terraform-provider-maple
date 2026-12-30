package provider

import (
	"context"
	"fmt"
	"net/url"

	"github.com/MapleTechLabs/terraform-provider-maple/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func dashboardDef() resourceDef {
	return resourceDef{
		typeName:   "dashboard",
		collection: "/v2/dashboards",
		fields: map[string]field{
			"time_range": {json: true},
			"widgets":    {json: true, jsonList: true},
			"sections":   {json: true, jsonList: true},
			"variables":  {json: true, jsonList: true},
		},
		schema: schema.Schema{
			Description: "A Maple dashboard. Widget, section and variable documents use the v2 wire shape: build the dashboard in the UI and copy them from `GET /v2/dashboards/{id}`, or import it.",
			Attributes: map[string]schema.Attribute{
				"id":          idAttribute("dash"),
				"name":        schema.StringAttribute{Required: true, Description: "Dashboard name."},
				"description": schema.StringAttribute{Optional: true, Description: "Shown under the dashboard name."},
				"tags":        stringList("Tags for filtering the dashboard list.", false),
				"time_range":  jsonAttribute("Default time range, e.g. `{ type = \"relative\", value = \"12h\" }` or `{ type = \"absolute\", start_time = \"…\", end_time = \"…\" }`. Defaults to the API's default when unset.", false, true),
				"widgets":     jsonAttribute("List of widget documents.", false, false),
				"sections":    jsonAttribute("List of collapsible widget groups. Widgets join one with `section_id` and `tab_id`; their `layout` is relative to the section's grid.", false, false),
				"variables":   jsonAttribute("List of dashboard variables.", false, false),
				"refresh_interval_seconds": schema.Int64Attribute{
					Optional:    true,
					Description: "Auto-refresh interval: one of 0, 5, 10, 30, 60, 300 or 900. Unset means no auto-refresh.",
				},
			},
		},
	}
}

func alertDestinationDef() resourceDef {
	secret := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Sensitive: true, Description: description}
	}
	return resourceDef{
		typeName:   "alert_destination",
		collection: "/v2/alerts/destinations",
		fields: map[string]field{
			"integration_key":        {writeOnly: true},
			"url":                    {writeOnly: true},
			"signing_secret":         {writeOnly: true},
			"webhook_url":            {writeOnly: true},
			"bot_token":              {writeOnly: true},
			"chat_id":                {writeOnly: true},
			"alert_source_config_id": {writeOnly: true},
			"token":                  {writeOnly: true},
			"team_id":                {writeOnly: true},
			"workspace_id":           {writeOnly: true, createOnly: true},
			"channel_id":             {writeOnly: true},
			"channel_label":          {readOnly: true},
			"summary":                {readOnly: true},
		},
		schema: schema.Schema{
			Description: "A notification channel that alert rules and uptime monitors deliver to. Credentials are write-only in the API, so Terraform cannot detect changes made to them outside Terraform.",
			Attributes: map[string]schema.Attribute{
				"id": idAttribute("dest"),
				"type": schema.StringAttribute{
					Required:      true,
					Description:   "Channel type: `pagerduty`, `webhook`, `discord`, `telegram`, `google-chat`, `microsoft-teams`, `incident-io`, `linear`, `email` or `chat`. Changing it replaces the destination.",
					Validators:    oneOf("pagerduty", "webhook", "discord", "telegram", "google-chat", "microsoft-teams", "incident-io", "linear", "email", "chat"),
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				},
				"name":                   schema.StringAttribute{Required: true, Description: "Display name."},
				"enabled":                schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether deliveries are sent. Defaults to `true`."},
				"integration_key":        secret("`pagerduty`: the Events API v2 integration key."),
				"url":                    schema.StringAttribute{Optional: true, Sensitive: true, Description: "`webhook`: the URL Maple POSTs to. Sensitive, since webhook URLs often carry a token."},
				"signing_secret":         secret("`webhook`: secret used to sign each request (optional)."),
				"webhook_url":            secret("`discord`, `google-chat`, `microsoft-teams`: the channel webhook URL."),
				"bot_token":              secret("`telegram`: the bot token."),
				"chat_id":                schema.StringAttribute{Optional: true, Description: "`telegram`: the chat to post to."},
				"alert_source_config_id": schema.StringAttribute{Optional: true, Description: "`incident-io`: the ID of the HTTP alert source in incident.io."},
				"token":                  secret("`incident-io`: the alert source's token."),
				"team_id":                schema.StringAttribute{Optional: true, Description: "`linear`: the team that gets an issue per incident. Connect Linear in Maple first."},
				"member_user_ids":        stringList("`email`: the organization members to email.", false),
				"workspace_id": schema.StringAttribute{
					Optional:      true,
					Description:   "`chat`: the linked chat workspace. Changing it replaces the destination.",
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				},
				"channel_id":    schema.StringAttribute{Optional: true, Description: "`chat`: the channel to post to."},
				"channel_label": schema.StringAttribute{Computed: true, Description: "Human-readable channel, as shown in Maple."},
				"summary":       schema.StringAttribute{Computed: true, Description: "One-line description of where alerts go."},
			},
		},
	}
}

func alertRuleDef() resourceDef {
	intOC := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, Computed: true, Description: description}
	}
	intOptional := func(description string) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, Description: description}
	}
	return resourceDef{
		typeName:   "alert_rule",
		collection: "/v2/alerts/rules",
		fields: map[string]field{
			"thresholds":            {json: true},
			"query_builder_draft":   {json: true},
			"notification_template": {json: true},
		},
		schema: schema.Schema{
			Description: "A Maple alert rule. Signal-specific fields (`apdex_threshold_ms`, `query_builder_draft`, `raw_query_*`) are validated by the API against `signal_type`.",
			Attributes: map[string]schema.Attribute{
				"id":   idAttribute("alrt"),
				"name": schema.StringAttribute{Required: true, Description: "Rule name, unique in the organization."},
				"signal_type": schema.StringAttribute{
					Required:    true,
					Description: "What the rule measures: `error_rate`, `p95_latency`, `p99_latency`, `apdex`, `throughput`, `builder_query`, `raw_query` or `uptime`.",
					Validators:  oneOf("error_rate", "p95_latency", "p99_latency", "apdex", "throughput", "builder_query", "raw_query", "uptime"),
				},
				"comparator": schema.StringAttribute{
					Required:    true,
					Description: "`gt`, `gte`, `lt`, `lte`, `eq`, `neq`, `between` or `not_between`.",
					Validators:  oneOf("gt", "gte", "lt", "lte", "eq", "neq", "between", "not_between"),
				},
				"window_minutes": schema.Int64Attribute{Required: true, Description: "Evaluation window, up to 1440."},
				"severity": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Description: "`warning` or `critical`. Derived from `thresholds` when those are set.",
					Validators:  oneOf("warning", "critical"),
				},
				"threshold":       schema.NumberAttribute{Optional: true, Computed: true, Description: "Breach threshold. Error rates are 0 to 1 ratios."},
				"threshold_upper": schema.NumberAttribute{Optional: true, Description: "Upper bound for `between` and `not_between`."},
				"thresholds":      jsonAttribute("Tiered thresholds, one per severity, as an alternative to `severity` + `threshold`: a list of `{ severity, value, upper, recovery_value, destination_ids, escalation_chain_id }`. Set `escalation_chain_id = null` to detach a chain; leaving it out keeps the current one. Read back from the API when unset.", false, true),
				"destination_ids": schema.ListAttribute{
					ElementType: types.StringType, Optional: true, Computed: true,
					Description: "`dest_…` IDs to notify, typically `maple_alert_destination.<name>.id`.",
				},
				"notes":   schema.StringAttribute{Optional: true, Description: "Runbook notes included in notifications."},
				"enabled": schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the rule is evaluated. Defaults to `true`."},
				"tags": schema.SetAttribute{
					ElementType: types.StringType,
					Optional:    true,
					Description: "Up to 20 lowercase tags.",
					Validators:  []validator.Set{setvalidator.ValueStringsAre(lowercaseValidator{})},
				},
				"service_names":                 stringList("Only evaluate these services.", false),
				"exclude_service_names":         stringList("Skip these services.", false),
				"environments":                  stringList("Only evaluate these `deployment.environment` values.", false),
				"group_by":                      stringList("Evaluate each group separately, e.g. `[\"service.name\"]`.", false),
				"evaluation_interval_minutes":   intOptional("How often the rule runs: 1, 5, 10, 15, 30 or 60. Unset uses Maple's default schedule."),
				"minimum_sample_count":          intOC("Skip windows with fewer samples than this."),
				"consecutive_breaches_required": intOC("Breaching evaluations in a row before the rule fires."),
				"breaches_out_of":               intOptional("Fire on `consecutive_breaches_required` breaches out of this many evaluations instead of in a row (up to 30)."),
				"consecutive_healthy_required":  intOC("Healthy evaluations in a row before an incident resolves."),
				"renotify_interval_minutes":     intOC("Re-send notifications for an open incident this often."),
				"apdex_threshold_ms":            schema.NumberAttribute{Optional: true, Description: "`apdex`: the satisfied-latency threshold T in milliseconds."},
				"query_builder_draft":           jsonAttribute("`builder_query`: the query builder draft, as the dashboard's query builder saves it.", false, false),
				"raw_query_sql":                 schema.StringAttribute{Optional: true, Description: "`raw_query`: the SQL to evaluate."},
				"raw_query_reducer": schema.StringAttribute{
					Optional:    true,
					Description: "`raw_query`: how rows reduce to one value: `identity`, `sum`, `avg`, `min` or `max`.",
					Validators:  oneOf("identity", "sum", "avg", "min", "max"),
				},
				"alert_on_no_data":      schema.BoolAttribute{Optional: true, Computed: true, Description: "Count a window with no data as a breach instead of skipping it."},
				"notification_template": jsonAttribute("Custom notification `title` and `body`, with optional per-channel `overrides`.", false, false),
			},
		},
	}
}

func apiKeyDef(rotateReplaces bool) resourceDef {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	idModifiers := []planmodifier.String{rotateChangesID{}}
	rotateDescription := "Any value; changing it rolls the key: Maple revokes it and issues a replacement with the same name, description, kind and scopes, a new ID and a new secret. For example the `id` of a `time_rotating` resource."
	var rotateModifiers []planmodifier.String
	if rotateReplaces {
		idModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
		rotateModifiers = replace
		rotateDescription = "Any value; changing it replaces the key: a new key with a new ID and secret is created, then the old one is revoked."
	}
	return resourceDef{
		typeName:   "api_key",
		collection: "/v2/api_keys",
		fields: map[string]field{
			"expires_in_seconds": {writeOnly: true, createOnly: true},
			// A keeper: Terraform-side only, never sent.
			"rotate":     {writeOnly: true, readOnly: true},
			"key_prefix": {readOnly: true},
			"secret":     {readOnly: true},
			"expires_at": {readOnly: true},
		},
		gone: func(obj client.Object) bool { return obj["revoked"] == true },
		update: func(ctx context.Context, c *client.Client, id string, plan, prior map[string]tftypes.Value) (client.Object, error) {
			// Every other input forces replacement, so an update is a rotation. A roll
			// revokes the key and returns its replacement under a new ID.
			if plan["rotate"].Equal(prior["rotate"]) {
				return c.Get(ctx, "/v2/api_keys/"+url.PathEscape(id))
			}
			return c.Post(ctx, "/v2/api_keys/"+url.PathEscape(id)+"/roll", nil)
		},
		schema: schema.Schema{
			Description: "A Maple API key. The secret is only returned when the key is created or rolled, and is stored in state: treat the state as sensitive. Destroying the resource revokes the key.",
			Attributes: map[string]schema.Attribute{
				"id": schema.StringAttribute{
					Computed:      true,
					Description:   "The `key_…` public ID. Rolling the key (changing `rotate`) issues a new ID.",
					PlanModifiers: idModifiers,
				},
				"name":        schema.StringAttribute{Required: true, Description: "Key name. Changing it replaces the key.", PlanModifiers: replace},
				"description": schema.StringAttribute{Optional: true, Description: "Changing it replaces the key.", PlanModifiers: replace},
				"scopes": schema.ListAttribute{
					ElementType: types.StringType, Optional: true,
					Description:   "Scopes like `dashboards:read` or `alerts:write`. Unset means full access. Changing them replaces the key.",
					PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
				},
				"kind": schema.StringAttribute{
					Optional: true, Computed: true,
					Description:   "`standard` (default) or `mcp`. Changing it replaces the key.",
					Validators:    oneOf("standard", "mcp"),
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured()},
				},
				"expires_in_seconds": schema.Int64Attribute{
					Optional: true, Description: "Lifetime from creation. Unset means the key does not expire. Changing it replaces the key.",
					PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				},
				"rotate": schema.StringAttribute{
					Optional:      true,
					Description:   rotateDescription,
					PlanModifiers: rotateModifiers,
				},
				"key_prefix": schema.StringAttribute{Computed: true, Description: "The visible start of the secret, as shown in Maple."},
				"secret":     schema.StringAttribute{Computed: true, Sensitive: true, Description: "The `maple_ak_…` secret."},
				"expires_at": schema.StringAttribute{Computed: true, Description: "When the key expires, if it does."},
			},
		},
	}
}

func scrapeTargetDef() resourceDef {
	return resourceDef{
		typeName:   "scrape_target",
		collection: "/v2/scrape_targets",
		fields: map[string]field{
			"target_type":      {createOnly: true},
			"auth_credentials": {writeOnly: true},
		},
		schema: schema.Schema{
			Description: "A Prometheus-format endpoint Maple scrapes for metrics.",
			Attributes: map[string]schema.Attribute{
				"id":   idAttribute("scrp"),
				"name": schema.StringAttribute{Required: true, Description: "Display name."},
				"target_type": schema.StringAttribute{
					Optional: true, Computed: true,
					Description:   "`prometheus` (default), `planetscale` or `supabase`. Changing it replaces the target.",
					Validators:    oneOf("prometheus", "planetscale", "supabase"),
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured()},
				},
				"url":                     schema.StringAttribute{Optional: true, Computed: true, Description: "The metrics endpoint to scrape."},
				"organization":            schema.StringAttribute{Optional: true, Description: "`planetscale`: the PlanetScale organization."},
				"include_branches":        stringList("`planetscale`: only scrape these branches.", false),
				"exclude_branches":        stringList("`planetscale`: skip these branches.", false),
				"scrape_interval_seconds": schema.Int64Attribute{Optional: true, Computed: true, Description: "Seconds between scrapes, 5 to 300."},
				"labels_json":             schema.StringAttribute{Optional: true, Description: "Extra labels added to every series, as a JSON object string."},
				"auth_type": schema.StringAttribute{
					Optional: true, Computed: true,
					Description: "`none` (default), `bearer`, `basic` or `token`.",
					Validators:  oneOf("none", "bearer", "basic", "token", "planetscale_oauth", "supabase_oauth"),
				},
				"auth_credentials": schema.StringAttribute{Optional: true, Sensitive: true, Description: "Credentials for `auth_type`, as JSON: `{ token }` for `bearer`, `{ username, password }` for `basic`, `{ tokenId, tokenSecret }` for `token`. Write-only in the API."},
				"service_name":     schema.StringAttribute{Optional: true, Description: "`service.name` given to the scraped series."},
				"enabled":          schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the target is scraped. Defaults to `true`."},
			},
		},
	}
}

func uptimeMonitorDef() resourceDef {
	return resourceDef{
		typeName:   "uptime_monitor",
		collection: "/v2/uptime_monitors",
		fields: map[string]field{
			"config":        {json: true},
			"kind":          {readOnly: true},
			"heartbeat_url": {readOnly: true},
			"alert_rule_id": {readOnly: true},
		},
		prepareBody: func(body map[string]any, create bool) error {
			if !create {
				return nil
			}
			config, _ := body["config"].(map[string]any)
			kind, _ := config["type"].(string)
			if kind == "" {
				return fmt.Errorf("config must have a type: http, tcp, dns, multistep or heartbeat")
			}
			body["kind"] = kind
			return nil
		},
		schema: schema.Schema{
			Description: "An HTTP, TCP, DNS, multistep or heartbeat uptime monitor.",
			Attributes: map[string]schema.Attribute{
				"id":   idAttribute("upm"),
				"name": schema.StringAttribute{Required: true, Description: "Display name."},
				"config": schema.StringAttribute{
					Required: true,
					Description: "The check, with `type` `http`, `tcp`, `dns`, `multistep` or `heartbeat`. Write it with `jsonencode(...)`. " +
						"Changing `type` replaces the monitor.",
					Validators:    []validator.String{jsonValidator{}},
					PlanModifiers: []planmodifier.String{configTypeChangeReplaces()},
				},
				"kind":             schema.StringAttribute{Computed: true, Description: "The monitor kind, from `config.type`."},
				"interval_seconds": schema.Int64Attribute{Optional: true, Computed: true, Description: "Seconds between checks, 30 to 3600."},
				"failures_to_down": schema.Int64Attribute{Optional: true, Computed: true, Description: "Failed checks in a row before the monitor is down, 1 to 10."},
				"service_name":     schema.StringAttribute{Optional: true, Description: "Attach the monitor to this service."},
				"enabled":          schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether checks run. Defaults to `true`."},
				"destination_ids":  stringList("`dest_…` IDs notified when the monitor goes down or recovers.", false),
				"heartbeat_url":    readOnlyString("`heartbeat`: the URL your job pings."),
				"alert_rule_id":    schema.StringAttribute{Computed: true, Description: "The alert rule that delivers this monitor's notifications."},
			},
		},
	}
}

func sloDef() resourceDef {
	return resourceDef{
		typeName:   "slo",
		collection: "/v2/slos",
		fields: map[string]field{
			"sli":           {json: true},
			"alerting":      {json: true},
			"alert_rule_id": {readOnly: true},
		},
		prepareBody: func(body map[string]any, _ bool) error {
			// The API keeps the destinations of a list left out of `alerting`.
			if alerting, ok := body["alerting"].(map[string]any); ok {
				for _, key := range []string{"critical_destination_ids", "warning_destination_ids"} {
					if alerting[key] == nil {
						alerting[key] = []any{}
					}
				}
			}
			return nil
		},
		schema: schema.Schema{
			Description: "A service level objective with burn rate alerts.",
			Attributes: map[string]schema.Attribute{
				"id":             idAttribute("slo"),
				"name":           schema.StringAttribute{Required: true, Description: "Display name."},
				"description":    schema.StringAttribute{Optional: true, Description: "Shown under the SLO name."},
				"service_name":   schema.StringAttribute{Required: true, Description: "The service the SLO measures."},
				"environments":   stringList("Only count these `deployment.environment` values.", false),
				"sli":            jsonAttribute("What counts as a good request: `{ type = \"availability\" }` or `{ type = \"latency\", threshold_ms = 250 }`. `threshold_ms` is 50, 100, 250, 500, 1000, 2500, 5000 or 10000.", true, false),
				"target_percent": schema.NumberAttribute{Required: true, Description: "Share of good requests to keep, e.g. `99.9`."},
				"window_days":    schema.Int64Attribute{Optional: true, Computed: true, Description: "Rolling window: 7, 28 or 30 (default)."},
				"alerting":       jsonAttribute("Burn rate alerts: `{ enabled, critical_destination_ids, warning_destination_ids }`. Fast burns page the critical destinations, slow burns the warning ones.", false, true),
				"alert_rule_id":  schema.StringAttribute{Computed: true, Description: "The alert rule that evaluates the burn rate."},
			},
		},
	}
}

func escalationChainDef() resourceDef {
	return resourceDef{
		typeName:   "escalation_chain",
		collection: "/v2/alerts/escalation_chains",
		fields:     map[string]field{"steps": {json: true}},
		schema: schema.Schema{
			Description: "Who gets notified, in order, until someone acknowledges an incident. Attach it to a `maple_alert_rule` with `escalation_chain_id` in `thresholds`. A chain a rule still uses cannot be deleted.",
			Attributes: map[string]schema.Attribute{
				"id":           idAttribute("esc"),
				"name":         schema.StringAttribute{Required: true, Description: "Display name."},
				"description":  schema.StringAttribute{Optional: true, Description: "Free-form notes."},
				"steps":        jsonAttribute("The steps in order, a list of `{ targets, wait_minutes }`. A target is `{ type = \"destination\", destination_id }`, `{ type = \"user\", user_id }` or `{ type = \"schedule\", schedule_id }`.", true, false),
				"repeat_count": schema.Int64Attribute{Optional: true, Computed: true, Description: "Extra passes over the whole chain after the first."},
			},
		},
	}
}

func onCallScheduleDef() resourceDef {
	return resourceDef{
		typeName:   "oncall_schedule",
		collection: "/v2/alerts/oncall_schedules",
		fields:     map[string]field{"layers": {json: true}},
		schema: schema.Schema{
			Description: "An on-call rotation. Page whoever is on call with a `schedule` target in a `maple_escalation_chain`. Overrides are managed in Maple.",
			Attributes: map[string]schema.Attribute{
				"id":          idAttribute("onc"),
				"name":        schema.StringAttribute{Required: true, Description: "Display name."},
				"description": schema.StringAttribute{Optional: true, Description: "Free-form notes."},
				"time_zone":   schema.StringAttribute{Required: true, Description: "IANA time zone the handoffs and restrictions use, e.g. `Europe/Berlin`."},
				"layers": jsonAttribute("The layers, bottom first, a list of `{ name, participants, rotation, starts_at, restrictions }`. "+
					"`participants` are `user_…` IDs. `rotation` is `{ kind = \"daily\", handoff_time }`, `{ kind = \"weekly\", handoff_weekday = \"mon\", handoff_time = \"09:00\" }` or `{ kind = \"custom\", length_hours }`. "+
					"`restrictions` limits the layer to weekly windows of `{ weekdays, start_time, end_time }`.", true, false),
			},
		},
	}
}

func maintenanceWindowDef() resourceDef {
	return resourceDef{
		typeName:   "maintenance_window",
		collection: "/v2/alerts/maintenance_windows",
		fields:     map[string]field{"matchers": {json: true}, "schedule": {json: true}},
		schema: schema.Schema{
			Description: "A planned window that holds back alert notifications, once or every week.",
			Attributes: map[string]schema.Attribute{
				"id":       idAttribute("mw"),
				"name":     schema.StringAttribute{Required: true, Description: "Display name."},
				"reason":   schema.StringAttribute{Optional: true, Description: "Why the window exists."},
				"matchers": jsonAttribute("Which alerts it covers: `{ rule_ids, tags, services, environments }`, each a list.", true, false),
				"schedule": jsonAttribute("`{ type = \"once\", starts_at, ends_at }` or `{ type = \"weekly\", time_zone, days, start_time, duration_minutes }`.", true, false),
				"enabled":  schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the window applies. Defaults to `true`."},
			},
		},
	}
}

func ingestRuleDef() resourceDef {
	return resourceDef{
		typeName:   "ingest_rule",
		collection: "/v2/ingest_rules",
		fields:     map[string]field{"conditions": {json: true, jsonList: true}, "action": {json: true}},
		schema: schema.Schema{
			Description: "A rule applied before telemetry is stored or billed: drop or sample matching records, redact values, or parse logs into attributes.",
			Attributes: map[string]schema.Attribute{
				"id":       idAttribute("irule"),
				"name":     schema.StringAttribute{Required: true, Description: "Display name."},
				"enabled":  schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the rule applies. Defaults to `true`."},
				"position": schema.Int64Attribute{Optional: true, Computed: true, Description: "Redact and parse rules run in ascending position. Defaults to after the last rule."},
				"signals": schema.ListAttribute{
					ElementType: types.StringType, Required: true,
					Description: "The signals it applies to: `traces`, `logs`, `metrics`.",
				},
				"conditions": jsonAttribute("Conditions that must all match, a list of `{ field, key, op, value, values }`. Unset matches everything.", false, false),
				"action":     jsonAttribute("`{ type = \"drop\", keep_percent }`, `{ type = \"redact\", keys, detectors, patterns, scopes, method }` or `{ type = \"parse\", steps }`.", true, false),
			},
		},
	}
}

func attributeMappingDef() resourceDef {
	return resourceDef{
		typeName:   "attribute_mapping",
		collection: "/v2/attribute_mappings",
		schema: schema.Schema{
			Description: "Copies or renames an attribute as telemetry arrives.",
			Attributes: map[string]schema.Attribute{
				"id":             idAttribute("amap"),
				"name":           schema.StringAttribute{Required: true, Description: "Display name."},
				"source_context": schema.StringAttribute{Required: true, Description: "Where to read `source_key`: `span` or `resource` attributes.", Validators: oneOf("span", "resource")},
				"source_key":     schema.StringAttribute{Required: true, Description: "The attribute to read."},
				"target_key":     schema.StringAttribute{Required: true, Description: "The attribute to write."},
				"operation":      schema.StringAttribute{Required: true, Description: "`copy` keeps the source attribute, `move` removes it.", Validators: oneOf("copy", "move")},
				"enabled":        schema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the mapping applies. Defaults to `true`."},
			},
		},
	}
}

func sourceDef() resourceDef {
	return resourceDef{
		typeName:   "source",
		collection: "/v2/sources",
		fields: map[string]field{
			"platform":            {createOnly: true},
			"allowed_signals":     {clearNull: true},
			"resource_attributes": {json: true, jsonList: true},
			"key_prefix":          {readOnly: true},
			"secret":              {readOnly: true},
		},
		schema: schema.Schema{
			Description: "A source of telemetry with its own ingest token, limits and attributes. The token is only returned on create and is stored in state: treat the state as sensitive. To rotate it, replace the resource.",
			Attributes: map[string]schema.Attribute{
				"id":   idAttribute("src"),
				"name": schema.StringAttribute{Required: true, Description: "Display name."},
				"platform": schema.StringAttribute{
					Required:      true,
					Description:   "What sends the data, e.g. `opentelemetry`, `nodejs`, `python`, `go`, `browser` or `kubernetes`. Changing it replaces the source.",
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				},
				"description":         schema.StringAttribute{Optional: true, Description: "Free-form notes."},
				"allowed_signals":     stringList("Signals the source may send: `traces`, `logs`, `metrics`, `sessions`, `events`. Unset allows all.", false),
				"rate_limit_rps":      schema.Int64Attribute{Optional: true, Description: "Maximum requests per second. Unset means no limit."},
				"resource_attributes": jsonAttribute("Resource attributes stamped on everything it sends, a list of `{ key, value, mode }`. `mode` is `set` (overwrite) or `default` (only when missing).", false, false),
				"expires_at":          schema.StringAttribute{Optional: true, Description: "RFC 3339 time the token stops working. Unset means never."},
				"key_prefix":          readOnlyString("The visible start of the token."),
				"secret": schema.StringAttribute{
					Computed: true, Sensitive: true,
					Description:   "The `maple_src_…` ingest token. Empty for an imported source.",
					PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				},
			},
		},
	}
}

func configTypeChangeReplaces() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.StateValue.IsNull() || req.PlanValue.IsUnknown() {
				return
			}
			before, errBefore := parseJSON(req.StateValue.ValueString())
			after, errAfter := parseJSON(req.PlanValue.ValueString())
			if errBefore != nil || errAfter != nil {
				return
			}
			typeOf := func(v any) any {
				m, _ := v.(map[string]any)
				return m["type"]
			}
			resp.RequiresReplace = typeOf(before) != typeOf(after)
		},
		"Changing config.type replaces the monitor.",
		"Changing `config.type` replaces the monitor.",
	)
}

// rotateChangesID keeps the API key ID across plans, except when `rotate`
// changes: the roll returns the replacement key under a new ID.
type rotateChangesID struct{}

func (rotateChangesID) Description(context.Context) string {
	return "The ID changes when the key is rolled."
}

func (m rotateChangesID) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (rotateChangesID) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var planned, prior types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rotate"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rotate"), &prior)...)
	if planned.Equal(prior) {
		resp.PlanValue = req.StateValue
	} else {
		resp.PlanValue = types.StringUnknown()
	}
}
