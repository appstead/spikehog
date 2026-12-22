package rulefile

import (
	"slices"
	"testing"
	"time"
)

func TestEachClientSettingBlocksOnlyWhatItCovers(t *testing.T) {
	const (
		kidsMAC = "3c:28:6d:11:22:b0"
		iotMAC  = "3c:28:6d:11:22:b1"
		plainIP = "192.168.0.30"
	)

	p := ParseProfiles(RenderProfiles(ProfilesDoc{
		Entries: []ProfileEntry{
			{Profile: ProfileKids, Client: kidsMAC, ID: "kid"},
			{Profile: ProfileIoT, Client: iotMAC, ID: "tv"},
		},
		Schedules:  map[string]Schedule{"kid": {Blocked: []Window{bedtime(t)}, Allow: []string{"*.school.example"}}},
		Categories: map[string][]string{"kid": {"social"}},
		IoT:        map[string][]string{"tv": {"*.tv.example"}},
		Quarantine: QuarantineBlock,
		Known:      []KnownClient{{Client: kidsMAC}, {Client: iotMAC}, {Client: plainIP}},
	}))

	monday := time.Date(2026, 12, 21, 12, 0, 0, 0, time.Local)
	night := time.Date(2026, 12, 21, 23, 0, 0, 0, time.Local)

	for _, tc := range []struct {
		name       string
		client     Client
		domain     string
		at         time.Time
		block      string
		names      []string
		safeSearch bool
	}{
		{"kids by day", p.Client(kidsMAC, ""), "video.example", monday, "", []string{KidsClient, KidsClient + "-social"}, true},
		{"kids at bedtime", p.Client(kidsMAC, ""), "video.example", night, BlockSchedule, []string{KidsClient, KidsClient + "-social"}, true},
		{"kids at bedtime, school", p.Client(kidsMAC, ""), "www.school.example", night, "", []string{KidsClient, KidsClient + "-social"}, true},
		{"iot on its list", p.Client(iotMAC, ""), "api.tv.example", night, "", nil, false},
		{"iot off its list", p.Client(iotMAC, ""), "tracker.example", monday, BlockIoT, nil, false},
		{"known plain device", p.Client("", plainIP), "video.example", night, "", nil, false},
		{"new device without internet", p.Client("", "192.168.0.99"), "video.example", monday, BlockQuarantine, []string{KidsClient}, false},
	} {
		v := tc.client.Decide(tc.domain, tc.at)
		if v.Block != tc.block || !slices.Equal(v.ClientNames, tc.names) || v.SafeSearch != tc.safeSearch {
			t.Errorf("%s: got %+v", tc.name, v)
		}
	}
}

func TestOnlyScheduledAndQuarantinedAnswersExpireSoon(t *testing.T) {
	p := ParseProfiles(RenderProfiles(ProfilesDoc{
		Entries: []ProfileEntry{
			{Profile: ProfileKids, Client: "192.168.0.20", ID: "kid"},
			{Profile: ProfileKids, Client: "192.168.0.21"},
		},
		Schedules:  map[string]Schedule{"kid": {Blocked: []Window{bedtime(t)}}},
		Quarantine: QuarantineFilter,
		Known:      []KnownClient{{Client: "192.168.0.20"}, {Client: "192.168.0.21"}},
	}))
	now := time.Now()

	for ip, want := range map[string]bool{"192.168.0.20": true, "192.168.0.21": false, "192.168.0.99": true} {
		if got := p.Client("", ip).Decide("a.example", now).ShortTTL; got != want {
			t.Errorf("%s: ShortTTL %v, want %v", ip, got, want)
		}
	}
}

func TestAPausedClientGetsNoAnswersUntilItsPauseEnds(t *testing.T) {
	const (
		phoneMAC = "3c:28:6d:11:22:c0"
		phoneIP  = "192.168.0.40"
		kidsIP   = "192.168.0.41"
		otherIP  = "192.168.0.42"
	)

	now := time.Date(2026, 12, 21, 19, 0, 0, 0, time.Local)
	end := now.Add(30 * time.Minute)

	p := ParseProfiles(RenderProfiles(ProfilesDoc{
		Entries: []ProfileEntry{{Profile: ProfileKids, Client: kidsIP, ID: "kid"}},
		Paused:  map[string]time.Time{phoneMAC: end, kidsIP: end},
		// a new device paused before its approval stays paused
		Quarantine: QuarantineFilter,
		Known:      []KnownClient{{Client: phoneIP, MAC: phoneMAC}, {Client: kidsIP}, {Client: otherIP}},
	}))

	for _, tc := range []struct {
		name   string
		client Client
		at     time.Time
		block  string
	}{
		{"standard device by its MAC address", p.Client(phoneMAC, phoneIP), now, BlockPause},
		{"kids device, even its school sites", p.Client("", kidsIP), now, BlockPause},
		{"the pause's last second", p.Client(phoneMAC, ""), end.Add(-time.Second), BlockPause},
		{"after the pause", p.Client(phoneMAC, ""), end, ""},
		{"another device", p.Client("", otherIP), now, ""},
	} {
		v := tc.client.Decide("www.example.org", tc.at)
		if v.Block != tc.block {
			t.Errorf("%s: block %q, want %q", tc.name, v.Block, tc.block)
		}

		if tc.block == BlockPause && !v.ShortTTL {
			t.Errorf("%s: a paused client's answers must expire soon", tc.name)
		}
	}
}
