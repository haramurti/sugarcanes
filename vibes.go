package sugarcubes

import "strings"

// Vibe is one small "if you were a…" answer on a letter. All are optional.
type Vibe struct {
	Key, Label, Example, Value string
	Picture                    bool // has an uploaded picture, served at /<Key>
}

// vibeKinds lists the questions in the order they are shown.
var vibeKinds = []Vibe{
	{Key: "character", Label: "The fictional character I think suits you", Example: "Howl, from Howl’s Moving Castle"},
	{Key: "weather", Label: "The weather I think suits you", Example: "the first rain in November"},
}

// vibeFields returns every question with the saved answer filled in.
// The new-letter form has nothing saved yet and passes nil, hence the any.
func vibeFields(friend any) []Vibe {
	f, _ := friend.(*Friend)
	if f == nil {
		f = &Friend{}
	}
	out := make([]Vibe, len(vibeKinds))
	for i, v := range vibeKinds {
		v.Value = f.Vibes[v.Key]
		v.Picture = f.MediaPath(v.Key) != ""
		out[i] = v
	}
	return out
}

// VibeCards returns only the answered questions, for the letter page.
func (f *Friend) VibeCards() []Vibe {
	var out []Vibe
	for _, v := range vibeFields(f) {
		if v.Value != "" || v.Picture {
			out = append(out, v)
		}
	}
	return out
}

// cleanVibes keeps known keys only, trimmed and capped.
func cleanVibes(in map[string]string) map[string]string {
	out := map[string]string{}
	for _, v := range vibeKinds {
		if s, ok := in[v.Key]; ok {
			r := []rune(strings.TrimSpace(s))
			if len(r) > 120 {
				r = r[:120]
			}
			out[v.Key] = string(r)
		}
	}
	return out
}

// pickVibes collects vibe answers from a lookup such as a form or info.txt.
func pickVibes(get func(key string) (string, bool)) map[string]string {
	out := map[string]string{}
	for _, v := range vibeKinds {
		if s, ok := get(v.Key); ok {
			out[v.Key] = s
		}
	}
	return out
}
