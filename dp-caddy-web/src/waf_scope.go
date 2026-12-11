package main

import (
	"errors"
	"slices"
)

type WAFScope struct {
	Scope    string   `json:"scope,omitempty"`
	SiteList []string `json:"siteList,omitempty"`
}
type WAFBuiltin struct {
	WAFScope
	ID     int  `json:"id"`
	Enable bool `json:"enable"`
}

func (s WAFScope) applies(domain string) bool {
	return s.Scope == "all" || s.Scope == "sites" && slices.Contains(s.SiteList, domain)
}
func (s WAFScope) validateScope(siteMap map[string]bool) error {
	if s.Scope == "all" && len(s.SiteList) == 0 {
		return nil
	}
	if s.Scope != "sites" {
		return errors.New(".langWafRange")
	}
	seen := map[string]bool{}
	for _, host := range s.SiteList {
		if !siteMap[host] || seen[host] {
			return errors.New(".langWafRange")
		}
		seen[host] = true
	}
	return nil
}
func (p WAFPolicy) validateGlobal(list []Record) error {
	if err := p.validate(); err != nil {
		return err
	}
	siteMap := map[string]bool{}
	for _, r := range list {
		siteMap[r.Domain] = true
	}
	seen := map[int]bool{}
	for _, r := range p.BuiltinList {
		if !wafCatalog[r.ID].Exclude || seen[r.ID] {
			return errors.New(".langWafExclude")
		}
		seen[r.ID] = true
		if err := r.validateScope(siteMap); err != nil {
			return err
		}
	}
	for _, r := range p.RuleList {
		if err := r.validateScope(siteMap); err != nil {
			return err
		}
	}
	for _, x := range p.ExceptionList {
		if err := x.validateScope(siteMap); err != nil {
			return err
		}
	}
	// Include a future site even if no site has been created yet.
	siteMap[""] = true
	for host := range siteMap {
		effective := p.forSite(host)
		if len(effective.RuleList) > 100 || len(effective.ExceptionList) > 100 {
			return errors.New(".langWafLimit")
		}
	}
	return nil
}

// A site can turn WAF off without losing its saved settings. Reject new explicit
// assignments to such a site, not existing assignments on unrelated policy saves.
func (p WAFPolicy) validateAssignment(previous WAFPolicy, list []Record) error {
	type assignment struct {
		host        string
		id          int
		exception   bool
		path, field string
	}
	off := map[string]bool{}
	for _, site := range list {
		if site.WAF == "off" {
			off[site.Domain] = true
		}
	}
	counts := map[assignment]int{}
	count := func(policy WAFPolicy, delta int) {
		add := func(scope WAFScope, key assignment) {
			for _, host := range scope.SiteList {
				if off[host] {
					key.host = host
					counts[key] += delta
				}
			}
		}
		for _, r := range policy.RuleList {
			add(r.WAFScope, assignment{id: r.ID})
		}
		for _, r := range policy.BuiltinList {
			add(r.WAFScope, assignment{id: r.ID})
		}
		for _, x := range policy.ExceptionList {
			add(x.WAFScope, assignment{id: x.ID, exception: true, path: x.Path, field: x.Field})
		}
	}
	count(previous, -1)
	count(p, 1)
	for _, n := range counts {
		if n > 0 {
			return errors.New(".langWafAssignSite")
		}
	}
	return nil
}
func (p WAFPolicy) forSite(domain string) WAFPolicy {
	var out WAFPolicy
	custom := map[int]bool{}
	for _, r := range p.BuiltinList {
		if !r.Enable || !r.applies(domain) {
			out.BuiltinList = append(out.BuiltinList, r)
		}
	}
	for _, r := range p.RuleList {
		if r.applies(domain) {
			out.RuleList = append(out.RuleList, r)
			custom[r.ID] = true
		}
	}
	for _, x := range p.ExceptionList {
		if x.applies(domain) && (wafCatalog[x.ID].Exclude || custom[x.ID]) {
			out.ExceptionList = append(out.ExceptionList, x)
		}
	}
	return out
}

// Copy scope slices before changing site names: commit can still roll back to the old state.
func (p WAFPolicy) changeSite(previous, next string) WAFPolicy {
	replace := func(s WAFScope) WAFScope {
		if i := slices.Index(s.SiteList, previous); i >= 0 {
			s.SiteList = slices.Clone(s.SiteList)
			if next == "" {
				s.SiteList = slices.Delete(s.SiteList, i, i+1)
			} else {
				s.SiteList[i] = next
			}
		}
		return s
	}
	p.RuleList = slices.Clone(p.RuleList)
	for i := range p.RuleList {
		p.RuleList[i].WAFScope = replace(p.RuleList[i].WAFScope)
	}
	p.BuiltinList = slices.Clone(p.BuiltinList)
	for i := range p.BuiltinList {
		p.BuiltinList[i].WAFScope = replace(p.BuiltinList[i].WAFScope)
	}
	p.ExceptionList = slices.Clone(p.ExceptionList)
	for i := range p.ExceptionList {
		p.ExceptionList[i].WAFScope = replace(p.ExceptionList[i].WAFScope)
	}
	return p
}

// Old installations assigned IDs independently per site. Reserve all original IDs before resolving collisions.
func (s *State) importSitePolicy() error {
	used, reserved := map[int]bool{}, map[int]bool{}
	for _, r := range s.WAFPolicy.RuleList {
		used[r.ID] = true
		reserved[r.ID] = true
	}
	for _, site := range s.List {
		for _, r := range site.WAFPolicy.RuleList {
			reserved[r.ID] = true
		}
	}
	free := 10000
	for i := range s.List {
		site := &s.List[i]
		p := site.WAFPolicy
		scope := WAFScope{Scope: "sites", SiteList: []string{site.Domain}}
		ids := map[int]int{}
		for _, r := range p.RuleList {
			old := r.ID
			if used[old] {
				for reserved[free] && free <= 19999 {
					free++
				}
				if free > 19999 {
					return errors.New("自定义 WAF 规则编号不足，无法安全迁移")
				}
				r.ID = free
				reserved[free] = true
			}
			ids[old] = r.ID
			used[r.ID] = true
			r.WAFScope = scope
			s.WAFPolicy.RuleList = append(s.WAFPolicy.RuleList, r)
		}
		for _, x := range p.ExceptionList {
			if id, ok := ids[x.ID]; ok {
				x.ID = id
			}
			x.WAFScope = scope
			s.WAFPolicy.ExceptionList = append(s.WAFPolicy.ExceptionList, x)
		}
		site.WAFPolicy = WAFPolicy{}
	}
	return s.WAFPolicy.validateGlobal(s.List)
}
