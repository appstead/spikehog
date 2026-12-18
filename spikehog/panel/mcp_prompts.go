package panel

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// periodWords names a network-report period, which search_queries takes as it is.
func periodWords(period string) (string, bool) {
	switch period {
	case "24h":
		return "24 hours", true
	case "7d":
		return "7 days", true
	default:
		return "", false
	}
}

// addMCPPrompts adds the ready requests a client offers its user, such as /mcp__spikehog__diagnose-site in
// Claude Code. Their arguments are checked, since they end up in the assistant's instructions.
func addMCPPrompts(srv *mcp.Server) {
	srv.AddPrompt(&mcp.Prompt{
		Name:        "diagnose-site",
		Title:       "Why does a site not open?",
		Description: "Find out why a site does not open on the network, and propose the smallest fix.",
		Arguments: []*mcp.PromptArgument{
			{Name: "domain", Description: "the site, such as example.com or a pasted link", Required: true},
			{Name: "device", Description: "the IP address of the device it fails on, if known"},
		},
	}, diagnoseSitePrompt)

	srv.AddPrompt(&mcp.Prompt{
		Name:        "network-report",
		Title:       "Network report",
		Description: "A short report on the network: queries, blocks, threats, new devices, what to do.",
		Arguments: []*mcp.PromptArgument{
			{Name: "period", Description: "24h (default) or 7d"},
		},
	}, networkReportPrompt)
}

func diagnoseSitePrompt(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	domain, err := NormalizeDomain(req.Params.Arguments["domain"])
	if err != nil {
		return nil, err
	}

	domain = strings.TrimPrefix(domain, wildcardPrefix)

	device, err := deviceAddr(strings.TrimSpace(req.Params.Arguments["device"]))
	if err != nil {
		return nil, err
	}

	on, deviceArg, checkArg := "", "", ""
	if device != "" {
		on = " on the device " + device
		deviceArg = fmt.Sprintf(", device %q", device)
		checkArg = fmt.Sprintf(" with device %q", device)
	}

	text := fmt.Sprintf(`A site does not open on my network: %[1]s%[2]s.

1. Call explain_domain with domain %[1]q: is it blocked now, by which list or rule, and which devices asked for it.
2. Call search_queries with domain %[1]q%[3]s and period 24h. A site often breaks because a domain it loads `+
		`from (a CDN, an API, a login page) is blocked, so look at the blocked names around it too.
3. If nothing is blocked, call run_check%[4]s to see whether the device uses spikehog at all.

Then tell me in plain words what happens and propose the smallest fix: allowing one domain rather than pausing `+
		`protection. Never allow a domain from a phishing or malware list unless I ask for it after you have told me. `+
		`Ask me before you change anything. Answer in the language I write in.`, domain, on, deviceArg, checkArg)

	return userPrompt("Why "+domain+" does not open", text), nil
}

func networkReportPrompt(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
	period := cmp.Or(strings.TrimSpace(req.Params.Arguments["period"]), "24h")

	words, ok := periodWords(period)
	if !ok {
		return nil, &toolInputError{msg: "period must be 24h or 7d"}
	}

	text := fmt.Sprintf(`Write a short report on my home network for the last %[1]s.

Use get_overview for the totals, search_queries with status threats and period %[2]s for phishing and malware `+
		`attempts and the devices behind them, search_queries with status blocked and period %[2]s for what was `+
		`blocked most, and list_devices for devices seen for the first time.

Cover: how many queries there were and how many were blocked; each threat, with its device and domain; the most `+
		`blocked domains, and whether one of them may have broken a site; new devices; and anything I should do. `+
		`Keep it short and plain, without jargon. Answer in the language I write in.`, words, period)

	return userPrompt("Network report for the last "+words, text), nil
}

func userPrompt(description, text string) *mcp.GetPromptResult {
	return &mcp.GetPromptResult{
		Description: description,
		Messages:    []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: text}}},
	}
}
