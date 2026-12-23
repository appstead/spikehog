package rulefile

import "time"

// The client settings that block a name before the user's rules and the lists see it; the journal shows them
// as list groups.
const (
	// BlockIoT: an iot client asked for a name off its list.
	BlockIoT = "iot"
	// BlockQuarantine: a quarantined client without internet (QuarantineBlock).
	BlockQuarantine = "quarantine"
	// BlockSchedule: a kids client inside a blocked window of its schedule, for a name its allow list lacks.
	BlockSchedule = "schedule"
	// BlockPause: a paused client, whatever its profile; nothing it asks for gets an answer.
	BlockPause = "pause"
)

// Verdict is what a client's own settings decide about one name. The DNS server (rulesresolver) and the
// panel's site check both act on it, so they cannot disagree.
type Verdict struct {
	// Block is BlockPause, BlockIoT, BlockQuarantine or BlockSchedule when the client's settings block the name; "" lets
	// it go on to the user's rules and the lists.
	Block string
	// ClientNames give the client its list groups (clientGroupsBlock); none means the default ones.
	ClientNames []string
	// SafeSearch: search engines answer the client with their safe variants.
	SafeSearch bool
	// ShortTTL: the client's answers must expire soon, so a schedule, a pause or an approval reaches it within a
	// minute.
	ShortTTL bool
}

// Decide is the client's verdict on name at now (the host's wall time, which schedules are on).
func (c Client) Decide(name string, now time.Time) Verdict {
	v := Verdict{
		ClientNames: c.ClientNames(),
		SafeSearch:  c.Profile == ProfileKids,
		ShortTTL:    c.Profile == ProfileQuarantine || c.Scheduled() || c.Paused(now),
	}

	switch {
	case c.Paused(now):
		v.Block = BlockPause
	case c.Profile == ProfileIoT:
		if _, ok := c.IoTAllows(name); !ok {
			v.Block = BlockIoT
		}
	case c.Profile == ProfileQuarantine && c.NoInternet:
		v.Block = BlockQuarantine
	case c.Scheduled() && c.ModeAt(now) == ModeBlocked:
		if _, ok := c.AllowedWhileBlocked(name); !ok {
			v.Block = BlockSchedule
		}
	}

	return v
}

// ClientNames are the client names that give a client its list groups: a kids client's and its categories',
// or the kids ones for a quarantined client.
func (c Client) ClientNames() []string {
	switch c.Profile {
	case ProfileKids:
		names := make([]string, 0, 1+len(c.Categories))
		names = append(names, KidsClient)

		for _, cat := range c.Categories {
			names = append(names, CategoryClient(cat))
		}

		return names
	case ProfileQuarantine:
		return []string{KidsClient}
	default:
		return nil
	}
}
