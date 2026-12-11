package main

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	crs "github.com/corazawaf/coraza-coreruleset/v4"
)

type WAFDefinition struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Condition string `json:"condition"`
	Target    string `json:"target"`
	Exclude   bool   `json:"exclude"`
}

// Only present detection/evaluation rules; setup, skipAfter and bookkeeping are not user policies.
var wafCatalog = func() map[int]WAFDefinition {
	result := map[int]WAFDefinition{}
	idPattern := regexp.MustCompile(`\bid:'?([0-9]+)`)
	msgPattern := regexp.MustCompile(`\bmsg:'((?:\\.|[^'\\])*)'`)
	nextLine := regexp.MustCompile(`\\\r?\n\s*`)
	files, err := fs.Glob(crs.FS, "@owasp_crs/*.conf")
	if err != nil {
		panic(err)
	}
	for _, file := range append(files, "@coraza.conf-recommended", "@crs-setup.conf.example") {
		b, err := fs.ReadFile(crs.FS, file)
		if err != nil {
			panic(err)
		}
		lines := strings.Split(nextLine.ReplaceAllString(string(b), ""), "\n")
		for i, line := range lines {
			if !strings.HasPrefix(line, "SecRule ") {
				continue
			}
			id, name := idPattern.FindStringSubmatch(line), msgPattern.FindStringSubmatch(line)
			if id == nil || name == nil {
				continue
			}
			n, _ := strconv.Atoi(id[1])
			title := name[1]
			switch n {
			case 930130:
				title = "请求路径匹配受保护文件"
			case 949110:
				title = "入站请求风险评分达到拦截门槛"
			case 911100:
				title = "请求方法不在允许列表中"
			}
			condition := line
			for j := i + 1; strings.Contains(line, ",chain,") || strings.Contains(line, `,chain"`); j++ {
				if j >= len(lines) || !strings.HasPrefix(strings.TrimSpace(lines[j]), "SecRule ") {
					break
				}
				line = strings.TrimSpace(lines[j])
				condition += "\n" + line
			}
			result[n] = WAFDefinition{ID: n, Name: title, Condition: condition, Target: strings.Fields(condition)[1], Exclude: n >= 911000 && n < 949000 || n >= 950000 && n < 959000}
		}
	}
	if len(result) == 0 {
		panic("WAF 规则目录为空")
	}
	return result
}()

type WAFRule struct {
	WAFScope
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Target   string `json:"target"`
	Key      string `json:"key,omitempty"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
	Action   string `json:"action"`
	Enable   bool   `json:"enable"`
}
type WAFException struct {
	WAFScope
	ID     int    `json:"id"`
	Path   string `json:"path,omitempty"`
	Field  string `json:"field,omitempty"`
	Enable bool   `json:"enable"`
}
type WAFPolicy struct {
	BuiltinList   []WAFBuiltin   `json:"builtinList,omitempty"`
	RuleList      []WAFRule      `json:"ruleList,omitempty"`
	ExceptionList []WAFException `json:"exceptionList,omitempty"`
}

var wafName = regexp.MustCompile(`^[\pL\pN _.-]{1,64}$`)
var wafLiteral = regexp.MustCompile(`^[\pL\pN ./_:@+-]{1,128}$`)
var wafField = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)
var wafPath = regexp.MustCompile(`^/[A-Za-z0-9/_.~-]{0,255}$`)
var wafTarget = map[string]string{"path": "REQUEST_FILENAME", "method": "REQUEST_METHOD", "argument": "ARGS"}
var wafOperator = map[string]string{"equals": "streq", "prefix": "beginsWith", "contains": "contains"}

func (p WAFPolicy) validate() error {
	if len(p.RuleList) > 10000 {
		return errors.New(".langWafLimit")
	}
	seen := map[int]bool{}
	for _, r := range p.RuleList {
		if r.ID < 10000 || r.ID > 19999 || seen[r.ID] || !wafName.MatchString(r.Name) || strings.TrimSpace(r.Name) == "" || !wafLiteral.MatchString(r.Value) || r.Value != strings.TrimSpace(r.Value) || wafTarget[r.Target] == "" || wafOperator[r.Operator] == "" || r.Target == "argument" && !wafField.MatchString(r.Key) || r.Target != "argument" && r.Key != "" || !slices.Contains([]string{"log", "block"}, r.Action) {
			return errors.New(".langWafRule")
		}
		seen[r.ID] = true
	}
	for _, x := range p.ExceptionList {
		if !seen[x.ID] && !wafCatalog[x.ID].Exclude {
			return errors.New(".langWafExclude")
		}
		if x.Path != "" && !wafPath.MatchString(x.Path) || x.Field != "" && !wafField.MatchString(x.Field) {
			return errors.New(".langWafScope")
		}
		if x.Field != "" && len(p.exceptionTargetList(x)) == 0 {
			return errors.New(".langWafField")
		}

	}
	return nil
}

// Limit field exclusions to parameter collections actually inspected by this rule.
func (p WAFPolicy) exceptionTargetList(x WAFException) []string {
	target := wafCatalog[x.ID].Target
	for _, r := range p.RuleList {
		if r.ID == x.ID && r.Target == "argument" && strings.EqualFold(r.Key, x.Field) {
			return []string{"ARGS"}
		}
	}
	var list []string
	for _, v := range strings.Split(target, "|") {
		col, key, _ := strings.Cut(v, ":")
		if slices.Contains([]string{"ARGS", "ARGS_GET", "ARGS_POST", "ARGS_NAMES", "ARGS_GET_NAMES", "ARGS_POST_NAMES"}, col) && (key == "" || strings.EqualFold(key, x.Field)) && !slices.Contains(list, col) {
			list = append(list, col)
		}
	}
	return list
}
func (p WAFPolicy) directives(mode string) string {
	var b strings.Builder
	b.WriteString("Include @coraza.conf-recommended\nInclude @crs-setup.conf.example\n")
	for i, x := range p.ExceptionList {
		if !x.Enable {
			continue
		}
		ctl := fmt.Sprintf("ctl:ruleRemoveById=%d", x.ID)
		if x.Field != "" {
			var targetList []string
			for _, col := range p.exceptionTargetList(x) {
				targetList = append(targetList, fmt.Sprintf("ctl:ruleRemoveTargetById=%d;%s:%s", x.ID, col, x.Field))
			}
			ctl = strings.Join(targetList, ",")
		}
		if x.Path == "" {
			b.WriteString("SecAction ")
		} else {
			fmt.Fprintf(&b, "SecRule REQUEST_FILENAME \"@streq %s\" ", x.Path)
		}
		fmt.Fprintf(&b, "\"id:%d,phase:1,pass,nolog,t:none,%s\"\n", 20000+i, ctl)
	}
	for _, r := range p.RuleList {
		if !r.Enable {
			continue
		}
		target := wafTarget[r.Target]
		if r.Key != "" {
			target += ":" + r.Key
		}
		act := "pass"
		if r.Action == "block" {
			act = "deny,status:403"
		}
		fmt.Fprintf(&b, "SecRule %s \"@%s %s\" \"id:%d,phase:2,t:none,%s,log,msg:'%s',logdata:'DP %%{MATCHED_VAR_NAME}',tag:'dp-literal/%s'\"\n", target, wafOperator[r.Operator], r.Value, r.ID, act, r.Name, r.Value)
	}
	b.WriteString("Include @owasp_crs/*.conf\n")
	for _, r := range p.BuiltinList {
		fmt.Fprintf(&b, "SecRuleRemoveById %d\n", r.ID)
	}
	b.WriteString("SecAuditEngine Off\nSecResponseBodyAccess Off\nSecRuleEngine ")
	if mode == "block" {
		b.WriteString("On")
	} else {
		b.WriteString("DetectionOnly")
	}
	return b.String()
}
