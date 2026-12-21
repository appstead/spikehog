package panel

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/0xERR0R/blocky/spikehog/blockyconf"
)

// categoryLists are the lists spikehog keeps itself, for categories no maintained list covers.
//
//go:embed categories/*.txt
var categoryLists embed.FS

// category is a list group a kids device can have besides its profile's. Its list is a URL, or one of
// categoryLists, which the panel writes next to the rule files.
type category struct {
	url  string
	file string
}

// Category names: the panel's API, devices.json and Blocky's list group names.
const (
	CategorySocial   = "social"
	CategoryGaming   = "gaming"
	CategoryGambling = "gambling"
	CategoryVideo    = "video"
)

// categories are the ones the panel offers. HaGeZi's medium gambling list: the full one has 700 000
// entries, too much for a board with 1 GB.
func categories() map[string]category {
	return map[string]category{
		CategorySocial:   {url: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/social.txt"},
		CategoryGaming:   {file: "gaming.txt"},
		CategoryGambling: {url: "https://cdn.jsdelivr.net/gh/hagezi/dns-blocklists@latest/wildcard/gambling.medium.txt"},
		CategoryVideo:    {file: "video.txt"},
	}
}

// ErrBadCategories is a category the panel does not offer, or categories for a device that is not a kids
// device.
var ErrBadCategories = errors.New("categories are social, gaming, gambling and video, on a kids device")

// normalizeCategories checks names against the offered categories; the result is sorted, without
// repeats, and nil for none.
func normalizeCategories(names []string) ([]string, error) {
	offered := categories()

	var out []string

	for _, n := range names {
		if _, ok := offered[n]; !ok {
			return nil, ErrBadCategories
		}

		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}

	slices.Sort(out)

	return out, nil
}

// categoryListPath is where the panel writes a list of categoryLists; Blocky reads it from there.
func categoryListPath(rulesDir, name string) string {
	return filepath.Join(rulesDir, "category-"+name+".txt")
}

// writeCategoryLists writes the lists of used categories that spikehog keeps, when their content differs:
// a new release brings new lists.
func writeCategoryLists(rulesDir string, used []string) error {
	for _, name := range used {
		c := categories()[name]
		if c.file == "" {
			continue
		}

		want, err := categoryLists.ReadFile("categories/" + c.file)
		if err != nil {
			return fmt.Errorf("read the %s list: %w", name, err)
		}

		path := categoryListPath(rulesDir, name)
		if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, want) {
			continue
		}

		if err := writeFileAtomic(path, want, ruleFileMode); err != nil {
			return fmt.Errorf("write the %s list: %w", name, err)
		}
	}

	return nil
}

// categoryGroups are the settings' list groups for the used categories. A group config.yml defines keeps
// its lists (Sources nil): the user chose them.
func categoryGroups(used []string, userGroups map[string]bool, rulesDir string) []blockyconf.CategoryGroup {
	out := make([]blockyconf.CategoryGroup, 0, len(used))

	for _, name := range used {
		g := blockyconf.CategoryGroup{Name: name}

		if !userGroups[name] {
			if c := categories()[name]; c.url != "" {
				g.Sources = []string{c.url}
			} else {
				g.Sources = []string{categoryListPath(rulesDir, name)}
			}
		}

		out = append(out, g)
	}

	return out
}

func categoryNames(groups []blockyconf.CategoryGroup) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.Name)
	}

	return out
}

// syncCategories gives Blocky the list groups of the categories kids devices use, and no others: a list
// no device uses would cost memory. A change restarts Blocky (spikehog-dns); it reports whether it did.
func (o *Ops) syncCategories() (bool, error) {
	o.settings.mu.Lock()
	defer o.settings.mu.Unlock()

	return o.syncCategoriesLocked()
}

// syncCategoriesLocked is syncCategories for a caller that holds o.settings.mu.
func (o *Ops) syncCategoriesLocked() (bool, error) {
	used := o.devices.UsedCategories()
	rulesDir := RulesPathsFor(o.cfg).Dir

	if err := writeCategoryLists(rulesDir, used); err != nil {
		return false, err
	}

	current, err := blockyconf.ReadSettings(o.settings.paths)
	if err != nil {
		return false, fmt.Errorf("read settings: %w", err)
	}

	st, err := blockyconf.ParseSettings(current)
	if err != nil {
		return false, fmt.Errorf("parse settings: %w", err)
	}

	if slices.Equal(categoryNames(st.Categories), used) {
		return false, nil
	}

	userCfg, err := o.loadWith(nil)
	if err != nil {
		return false, fmt.Errorf("load config.yml: %w", err)
	}

	userGroups := map[string]bool{}
	for name := range userCfg.Blocking.Denylists {
		userGroups[name] = true
	}

	st.Categories = categoryGroups(used, userGroups, rulesDir)

	next, err := st.Marshal()
	if err != nil {
		return false, err
	}

	if _, err := o.loadWith(next); err != nil {
		return false, fmt.Errorf("the DNS server would reject the categories: %w", err)
	}

	if err := writeFileAtomic(o.settings.paths.Settings(), next, secretFileMode); err != nil {
		return false, fmt.Errorf("write settings: %w", err)
	}

	o.log.Info("Ops.syncCategories: list groups of kids devices changed; the DNS server restarts", "categories", used)

	return true, nil
}
