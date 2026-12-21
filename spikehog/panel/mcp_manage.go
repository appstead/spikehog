package panel

import (
	"context"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// manageNote ends the description of every tool that changes spikehog.
const manageNote = " Needs an access token with manage access; ask the user before calling it."

// errReadToken tells the assistant, and through it the user, how to get the access the tool needs.
var errReadToken = &toolInputError{msg: "this access token may only read. To let an assistant change spikehog, " +
	"create a token with manage access in the panel: Settings, AI assistants."}

// mcpActorPrefix marks an Ops actor as an assistant's token in the log, next to people's IP addresses.
const mcpActorPrefix = "mcp:"

// change marks a tool that writes; destructive says whether it can weaken protection or undo what the user set.
func change(destructive bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(destructive), IdempotentHint: true, OpenWorldHint: new(false)}
}

// mcpWrite runs a manage tool: the token must have manage access, and a write that succeeds is logged with
// the token's name.
func mcpWrite[Out any](
	s *Server, req *mcp.CallToolRequest, tool string, write func(actor string) (Out, error),
) (Out, error) {
	var none Out

	name, ok := manageToken(req)
	if !ok {
		return none, errReadToken
	}

	if s.standby.paired() != "" && syncedTool(tool) {
		return none, ErrStandbyManaged
	}

	out, err := write(mcpActorPrefix + name)
	if err != nil {
		return none, s.toolError(tool, err)
	}

	s.log.Info("mcp write", "tool", tool, "token", name)

	return out, nil
}

// manageToken is the name of the request's token, if the token has manage access.
func manageToken(req *mcp.CallToolRequest) (string, bool) {
	if req == nil || req.Extra == nil || req.Extra.TokenInfo == nil {
		return "", false
	}

	info := req.Extra.TokenInfo
	if !slices.Contains(info.Scopes, string(ScopeManage)) {
		return "", false
	}

	name, _ := info.Extra[mcpTokenName].(string)

	return name, true
}

type pauseInput struct {
	Minutes int `json:"minutes" jsonschema:"how long blocking stays off, 1 to 1440 minutes"`
}

type allowInput struct {
	Domain        string `json:"domain"                   jsonschema:"a domain such as example.com; subdomains too"`
	ConfirmThreat bool   `json:"confirm_threat,omitempty" jsonschema:"true only if the user still wants a threat allowed"`
}

type removeRuleInput struct {
	Domain string `json:"domain" jsonschema:"the rule's domain, as list_rules gives it"`
	Action string `json:"action" jsonschema:"allow or block: which of the domain's rules to remove"`
}

type updateDeviceInput struct {
	ID      string  `json:"id"                jsonschema:"the device's id from list_devices"`
	Name    *string `json:"name,omitempty"    jsonschema:"up to 40 characters; empty clears it; omit to keep it"`
	Profile string  `json:"profile,omitempty" jsonschema:"standard, kids or iot; omit to keep it"`
}

// settingsInput is settingsChange with descriptions for the assistant; the fields must stay the same.
type settingsInput struct {
	Provider         *string  `json:"provider,omitempty"         jsonschema:"secure (Quad9), cloudflare, google, custom"`
	Servers          []string `json:"servers,omitempty"          jsonschema:"for provider custom: 1 to 4 DNS servers"`
	BlockType        *string  `json:"blockType,omitempty"        jsonschema:"blocked query answer: zeroIp or nxDomain"`
	RefreshPeriodSec *int     `json:"refreshPeriodSec,omitempty" jsonschema:"blocklist download period, 3600 to 604800 s"`
	Rebinding        *bool    `json:"rebinding,omitempty"        jsonschema:"protection from DNS rebinding"`
	Prefetching      *bool    `json:"prefetching,omitempty"      jsonschema:"prefetch popular names into the cache"`
	LogRetentionDays *int     `json:"logRetentionDays,omitempty" jsonschema:"how many days the journal keeps, 1 to 365"`
	BlockBypass      *bool    `json:"blockBypass,omitempty"      jsonschema:"block encrypted DNS servers for all devices"`
	NRD              *string  `json:"nrd,omitempty"              jsonschema:"block new domains: off, generated, all"`

	LocalNames  *[]LocalName `json:"localNames,omitempty"  jsonschema:"all local names: label + private IP"`
	LocalSuffix *string      `json:"localSuffix,omitempty" jsonschema:"local names' suffix: lan, home.arpa or internal"`
}

func (s *Server) addMCPManageTools(srv *mcp.Server) {
	s.addProtectionTools(srv)
	s.addRuleTools(srv)
	s.addConfigTools(srv)
}

// addProtectionTools: pausing and resuming blocking.
func (s *Server) addProtectionTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "pause_protection",
		Description: "Stop blocking for the whole network for some minutes; it comes back by itself." + manageNote,
		Annotations: change(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in pauseInput) (*mcp.CallToolResult, protectionStatus, error) {
		out, err := mcpWrite(s, req, "pause_protection", func(actor string) (protectionStatus, error) {
			return s.Pause(ctx, in.Minutes, actor)
		})

		return nil, out, err
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "resume_protection",
		Description: "Turn blocking back on now, ending a pause." + manageNote,
		Annotations: change(false),
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, protectionStatus, error) {
		out, err := mcpWrite(s, req, "resume_protection", func(actor string) (protectionStatus, error) {
			return s.Resume(ctx, actor)
		})

		return nil, out, err
	})
}

// addRuleTools: the network's allow and block rules.
func (s *Server) addRuleTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "allow_domain",
		Description: "Let every device reach a domain and its subdomains, even when a blocklist has it. " +
			"A domain on a phishing or malware list is refused unless confirm_threat is true: tell the user " +
			"first, and set it only when they still want it." + manageNote,
		Annotations: change(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in allowInput) (*mcp.CallToolResult, ruleChange, error) {
		out, err := mcpWrite(s, req, "allow_domain", func(actor string) (ruleChange, error) {
			return s.allowDomain(ctx, in, actor)
		})

		return nil, out, err
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "block_domain",
		Description: "Block a domain and its subdomains for every device." + manageNote,
		Annotations: change(false),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in domainInput) (*mcp.CallToolResult, ruleChange, error) {
		out, err := mcpWrite(s, req, "block_domain", func(actor string) (ruleChange, error) {
			rc, _, err := s.SetRule(ctx, in.Domain, ActionBlock, actor)

			return rc, err
		})

		return nil, out, err
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "remove_rule",
		Description: "Remove a domain's allow or block rule: the blocklists decide about it again. Rules from " +
			"files in config/ cannot be removed here." + manageNote,
		Annotations: change(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in removeRuleInput) (*mcp.CallToolResult, ruleChange, error) {
		out, err := mcpWrite(s, req, "remove_rule", func(actor string) (ruleChange, error) {
			action := RuleAction(in.Action)
			if action != ActionAllow && action != ActionBlock {
				return ruleChange{}, &toolInputError{msg: "action must be allow or block"}
			}

			return s.RemoveRule(ctx, in.Domain, action, actor)
		})

		return nil, out, err
	})
}

// addConfigTools: devices, blocklists and settings.
func (s *Server) addConfigTools(srv *mcp.Server) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "update_device",
		Description: "Name a device, or give it the kids profile (adult sites blocked, safe search), the " +
			"iot profile (only the domains on its own list; it first learns them for a week, and the user " +
			"reviews the list in the panel) or the standard one." + manageNote,
		Annotations: change(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in updateDeviceInput) (
		*mcp.CallToolResult, deviceUpdate, error,
	) {
		up, err := mcpWrite(s, req, "update_device", func(actor string) (deviceUpdate, error) {
			return s.UpdateDevice(ctx, in.ID, deviceChange(in), actor)
		})

		return nil, up, err
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "refresh_blocklists",
		Description: "Download every blocklist again, in the background; list_blocklists shows the progress." +
			manageNote,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(true)},
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ noInput) (*mcp.CallToolResult, RefreshState, error) {
		out, err := mcpWrite(s, req, "refresh_blocklists", func(actor string) (RefreshState, error) {
			return s.RefreshLists(ctx, actor), nil
		})

		return nil, out, err
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name: "change_settings",
		Description: "Change the DNS provider, the answer to blocked queries, how often blocklists are " +
			"downloaded, rebinding protection, prefetching or how long the journal keeps. Omitted fields keep " +
			"their value. The DNS service restarts with the change, which takes a few seconds." + manageNote,
		Annotations: change(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in settingsInput) (*mcp.CallToolResult, settingsView, error) {
		out, err := mcpWrite(s, req, "change_settings", func(string) (settingsView, error) {
			return s.ChangeSettings(ctx, settingsChange(in))
		})

		return nil, out, err
	})
}

// allowDomain allows a domain unless a threats list blocks it, now or lately, and the user did not confirm.
func (s *Server) allowDomain(ctx context.Context, in allowInput, actor string) (ruleChange, error) {
	ex, err := s.ExplainDomain(ctx, in.Domain)
	if err != nil {
		return ruleChange{}, err
	}

	if ex.Threat && !in.ConfirmThreat {
		return ruleChange{}, &toolInputError{msg: ex.Domain + " is on a phishing or malware list (explain_domain " +
			"has the details). Tell the user; call again with confirm_threat true only if they still want it allowed."}
	}

	rc, _, err := s.SetRule(ctx, in.Domain, ActionAllow, actor)

	return rc, err
}

// deviceChange is the input's name and profile; what it leaves out stays as it is.
func deviceChange(in updateDeviceInput) DeviceChange {
	change := DeviceChange{Name: in.Name}
	if in.Profile != "" {
		p := Profile(in.Profile)
		change.Profile = &p
	}

	return change
}

// syncedTool: the tools that change what a standby copies from its primary (standbyReadOnly's paths).
func syncedTool(tool string) bool {
	switch tool {
	case "allow_domain", "block_domain", "remove_rule", "update_device", "change_settings":
		return true
	}

	return false
}
