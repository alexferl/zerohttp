package prefer

import "testing"

func FuzzParse(f *testing.F) {
	f.Add("respond-async")
	f.Add("wait=10")
	f.Add(`return=representation; foo="bar,baz"`)
	f.Add(`wait="unterminated`)
	f.Add("handling=strict, wait=0")
	f.Add("")
	f.Add(",;=")

	f.Fuzz(func(t *testing.T, header string) {
		prefs := Parse(header)
		_ = prefs.Applied(RespondAsync, Wait, Handling, Return)
	})
}
