package nlp

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Lang is a supported input/reply language. Auto detects from each input;
// explicit values lock the session language (S2 will expose this via /lang).
type Lang string

const (
	Auto Lang = "auto"
	Zh   Lang = "zh"
	En   Lang = "en"
	Ja   Lang = "ja"
)

// ParseLang accepts the token form used by /lang and TERMITY_LANG.
func ParseLang(s string) (Lang, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto", "detect":
		return Auto, true
	case "zh", "zh-cn", "cn", "chinese", "中文":
		return Zh, true
	case "en", "en-us", "english", "英语":
		return En, true
	case "ja", "ja-jp", "jp", "japanese", "日本語":
		return Ja, true
	}
	return Auto, false
}

func (l Lang) String() string { return string(l) }

// Detect chooses a language from Unicode script counts. Kana is a strong
// signal for Japanese; Han and Latin decide between Chinese and English.
func Detect(s string) Lang {
	var han, kana, latin int
	for _, r := range s {
		switch {
		case r >= 0x3040 && r <= 0x30ff:
			kana++
		case unicode.In(r, unicode.Han):
			han++
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			latin++
		}
	}
	if kana > 0 {
		return Ja
	}
	if han == 0 {
		return En
	}
	// Some Japanese verbs are written only in Han characters (診断, 履歴).
	// Check language-specific aliases before falling back to Chinese.
	if hasLanguageAlias(Ja, s) && !hasLanguageAlias(Zh, s) {
		return Ja
	}
	if hasLanguageAlias(Zh, s) && !hasLanguageAlias(Ja, s) {
		return Zh
	}
	if latin == 0 {
		return Zh
	}
	if han >= latin {
		return Zh
	}
	return En
}

func hasLanguageAlias(lang Lang, s string) bool {
	for _, aliases := range loadCatalog(lang).Verbs {
		for _, alias := range aliases {
			if _, ok := findAlias(Normalize(s), alias); ok {
				return true
			}
		}
	}
	return false
}

// Resolution is the structured result of a natural-language command.
type Resolution struct {
	Cmd        string
	Args       []string
	Lang       Lang
	Matched    string
	Confidence float64
	Ambiguous  []string
	NLRaw      string
}

// ErrorKind identifies a parse failure so the REPL can pick a localized hint.
type ErrorKind string

const (
	ErrEmpty     ErrorKind = "empty"
	ErrNoIntent  ErrorKind = "no_intent"
	ErrAmbiguous ErrorKind = "ambiguous"
	ErrBadSlot   ErrorKind = "bad_slot"
)

// ResolveError is a parse failure with localized message data.
type ResolveError struct {
	Kind       ErrorKind
	Lang       Lang
	Candidates []string
	Detail     string
	Accepted   string
}

func (e *ResolveError) Error() string { return e.Message(e.Lang) }

// Message renders the error in the requested language.
func (e *ResolveError) Message(lang Lang) string {
	key := "err." + string(e.Kind)
	switch e.Kind {
	case ErrAmbiguous:
		return Tf(key, lang, strings.Join(e.Candidates, ", "))
	case ErrBadSlot:
		return Tf(key, lang, e.Detail, e.Accepted)
	default:
		return T(key, lang)
	}
}

// Resolve parses line into a canonical command and arguments. preferred may
// be Auto (detect per input) or an explicit session language.
func Resolve(line string, preferred Lang) (*Resolution, error) {
	raw := strings.TrimSpace(line)
	lang := preferred
	if lang == "" || lang == Auto {
		lang = Detect(raw)
	}

	if raw == "" {
		return nil, &ResolveError{Kind: ErrEmpty, Lang: lang}
	}

	norm := Normalize(raw)
	hit, err := matchVerb(norm)
	if err != nil {
		return nil, localizeError(err, lang)
	}

	args, err := extractSlots(hit, norm)
	if err != nil {
		return nil, localizeError(err, lang)
	}

	return &Resolution{
		Cmd:        hit.Verb,
		Args:       args,
		Lang:       lang,
		Matched:    hit.Alias,
		Confidence: hit.Confidence,
		NLRaw:      raw,
	}, nil
}

func localizeError(err error, lang Lang) error {
	if re, ok := err.(*ResolveError); ok && re.Lang == "" {
		re.Lang = lang
	}
	return err
}

// verbHit is the winning verb match.
type verbHit struct {
	Verb       string
	Alias      string
	Confidence float64
	Token      string // source token for a typo fallback match
}

// aliasPenalty discounts aliases that are conditions rather than intents:
// "数据库" is a service slot, "模式" is part of "开发模式". Such aliases score
// zero, so an actual verb alias like "启动" / "起動" wins the routing.
// aliasPenaltyFor discounts verb aliases that are really condition tokens.
// An exact slot-alias match is fully discounted (e.g. verb alias "数据库" is
// the db service slot); a substring of a longer slot alias (e.g. "运行时" in
// "设置运行时") is discounted by one rune. The action slot is exempt when the
// action name equals the verb itself ("start" the verb vs action "start").
func aliasPenaltyFor(verb, alias string) int {
	penalty := 0
	for _, kind := range []string{"service", "mode", "flag", "action", "target", "deptarget", "provider", "lang"} {
		for _, key := range slotKeys(kind) {
			if kind == "action" && key == verb {
				continue
			}
			for _, a := range slotAliases(kind, key) {
				if a == alias {
					return utf8.RuneCountInString(alias)
				}
				if strings.Contains(a, alias) && penalty < 1 {
					penalty = 1
				}
			}
		}
	}
	return penalty
}

type aliasHit struct {
	Key        string
	Alias      string
	Pos        int
	Runes      int
	Confidence float64
	Token      string
}

func bestAlias(hits []aliasHit) aliasHit {
	if len(hits) == 0 {
		return aliasHit{}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Runes != hits[j].Runes {
			return hits[i].Runes > hits[j].Runes
		}
		// Rightmost equal-scoring alias wins: "切换到开发模式" is the mode
		// command, while "用开发模式启动..." is the start command.
		return hits[i].Pos > hits[j].Pos
	})
	return hits[0]
}

// matchVerb resolves the intent. Exact aliases win; a Damerau typo fallback
// applies to Latin tokens only.
func matchVerb(norm string) (verbHit, error) {
	var hits []aliasHit
	for verb, aliases := range verbAliases() {
		for _, alias := range aliases {
			idx, ok := findAlias(norm, alias)
			if !ok {
				continue
			}
			runes := utf8.RuneCountInString(alias) - aliasPenaltyFor(verb, alias)
			if runes < 0 {
				runes = 0
			}
			hits = append(hits, aliasHit{
				Key: verb, Alias: alias, Pos: idx,
				Runes: runes, Confidence: 1,
			})
		}
	}

	if len(hits) == 0 {
		return fuzzyVerb(norm)
	}

	best := bestAlias(hits)
	return verbHit{Verb: best.Key, Alias: best.Alias, Confidence: best.Confidence}, nil
}

func fuzzyVerb(norm string) (verbHit, error) {
	var hits []aliasHit
	for _, token := range latinTokens(norm) {
		if len(token) < 3 {
			continue
		}
		for verb, aliases := range verbAliases() {
			for _, alias := range aliases {
				if !latinAlias(alias) || len(alias) < 3 {
					continue
				}
				d := damerauLevenshtein(token, alias)
				if d > 2 {
					continue
				}
				hits = append(hits, aliasHit{
					Key: verb, Alias: alias, Pos: strings.Index(norm, token),
					Runes: 100 - d, Confidence: 0.7 - float64(d)*0.1,
					Token: token,
				})
			}
		}
	}
	if len(hits) == 0 {
		return verbHit{}, &ResolveError{Kind: ErrNoIntent}
	}
	best := bestAlias(hits)
	return verbHit{Verb: best.Key, Alias: best.Alias, Confidence: best.Confidence, Token: best.Token}, nil
}

// argSpecs defines the legal conditions (slots) for each command. The order
// is the argument order expected by the existing handlers.
var argSpecs = map[string][]string{
	"start":   {"mode", "service"},
	"restart": {"mode", "service"},
	"stop":    {"service"},
	"destroy": {"service"},
	"status":  {},
	"health":  {},
	"doctor":  {},
	"logs":    {"flag", "service"},
	"dev":     {"action", "target"},
	"deps":    {"action", "deptarget"},
	"lang":    {"lang"},
	"app":     {"action", "name"},
	"db":      {"action", "provider", "service"},
	"mode":    {"mode"},
	"recent":  {"name"},
	"help":    {},
	"exit":    {},
}

func acceptedValues(kind string) string {
	return strings.Join(slotKeys(kind), ", ")
}

func findSlot(kind, work string) (aliasHit, *ResolveError) {
	var hits []aliasHit
	for _, key := range slotKeys(kind) {
		for _, alias := range slotAliases(kind, key) {
			idx, ok := findAlias(work, alias)
			if !ok {
				continue
			}
			hits = append(hits, aliasHit{
				Key: key, Alias: alias, Pos: idx,
				Runes: utf8.RuneCountInString(alias), Confidence: 1,
			})
		}
	}
	return bestAlias(hits), nil
}

// removeSameVerbAliases drops leftover occurrences of aliases belonging to
// the same verb (e.g. "dev build" after "build" was the winning match).
func removeSameVerbAliases(verb, work string) string {
	aliases := append([]string(nil), verbAliases()[verb]...)
	sort.SliceStable(aliases, func(i, j int) bool {
		return utf8.RuneCountInString(aliases[i]) > utf8.RuneCountInString(aliases[j])
	})
	for _, alias := range aliases {
		work = removeAlias(work, alias)
	}
	return work
}

func hasSlot(kind, key, work string) bool {
	for _, alias := range slotAliases(kind, key) {
		if _, ok := findAlias(work, alias); ok {
			return true
		}
	}
	return false
}

func removeAllAliases(work, kind string) string {
	for _, key := range slotKeys(kind) {
		for _, alias := range slotAliases(kind, key) {
			work = removeAlias(work, alias)
		}
	}
	return work
}

func classifyAction(alias string) string {
	for _, key := range []string{"cache-clean", "build", "install", "verify", "start", "stop", "setenv", "list", "enable", "disable"} {
		for _, a := range slotAliases("action", key) {
			if _, ok := findAlias(alias, a); ok {
				return key
			}
		}
	}
	return ""
}

func classifyFlag(alias string) string {
	for _, key := range []string{"off", "follow"} {
		for _, a := range slotAliases("flag", key) {
			if _, ok := findAlias(alias, a); ok {
				if key == "off" {
					return "off"
				}
				return "-f"
			}
		}
	}
	return ""
}

// extractSlots turns the remaining text into canonical argument tokens.
func extractSlots(hit verbHit, norm string) ([]string, error) {
	work := removeAlias(norm, hit.Alias)
	if hit.Token != "" {
		work = strings.Replace(work, hit.Token, " ", 1)
	}
	work = removeSameVerbAliases(hit.Verb, work)
	spec := argSpecs[hit.Verb]
	args := make([]string, 0, len(spec))

	// Classify from the whole line: the winning verb alias may have been
	// "dev" while "build" was the action, or "log" while "off" was the flag.
	preAction := ""
	preFlag := ""
	if hit.Verb == "dev" || hit.Verb == "deps" || hit.Verb == "db" {
		preAction = classifyAction(norm)
	}
	if hit.Verb == "logs" {
		preFlag = classifyFlag(norm)
	}

	for _, slot := range spec {
		switch slot {
		case "name":
			continue // handled after other slots and stopwords
		case "action", "target":
			keyAlias, err := findSlot(slot, work)
			if err != nil {
				err.Accepted = acceptedValues(slot)
				return nil, err
			}
			if slot == "action" && preAction != "" {
				keyAlias.Key = preAction
			}
			if keyAlias.Key != "" {
				args = append(args, keyAlias.Key)
			}
			work = removeAllAliases(work, slot)
		case "mode", "service", "deptarget", "lang", "provider":
			keyAlias, err := findSlot(slot, work)
			if err != nil {
				err.Accepted = acceptedValues(slot)
				return nil, err
			}
			if keyAlias.Key != "" {
				args = append(args, keyAlias.Key)
			}
			work = removeAllAliases(work, slot)
		case "flag":
			flag := preFlag
			if flag == "" {
				// "off" wins over "follow" even when a particle separates
				// them (e.g. Japanese "フォローを解除").
				if hasSlot("flag", "off", work) {
					flag = "off"
				} else if hasSlot("flag", "follow", work) {
					flag = "-f"
				}
			}
			work = removeAllAliases(work, "flag")
			if flag != "" {
				args = append(args, flag)
			}
		}
	}

	work = removeStopwords(work)
	work = strings.TrimSpace(strings.Trim(work, " .,:;!?-_"))

	needsName := false
	for _, slot := range spec {
		if slot == "name" {
			needsName = true
		}
	}
	if needsName {
		if work != "" {
			args = append(args, strings.Trim(work, "\"'「」"))
			work = ""
		} else if len(args) > 0 && (args[0] == "enable" || args[0] == "disable") {
			return nil, &ResolveError{Kind: ErrBadSlot, Detail: "(missing name)", Accepted: "application name"}
		}
	}

	if work != "" {
		if hit.Verb != "deps" {
			if candidates, ok := ambiguousHints()[work]; ok {
				return nil, &ResolveError{Kind: ErrAmbiguous, Candidates: candidates}
			}
		}
		return nil, &ResolveError{Kind: ErrBadSlot, Detail: work, Accepted: strings.Join(spec, ", ")}
	}

	return args, nil
}
