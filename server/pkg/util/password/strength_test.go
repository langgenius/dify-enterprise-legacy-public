package password

import (
	"testing"

	"github.com/nbutton23/zxcvbn-go"
)

func TestCheckStrength(t *testing.T) {
	password := "difyai123456"
	result := zxcvbn.PasswordStrength(password, []string{})
	t.Log(result.Password)
	t.Log(result.Score)
	t.Log(result.CalcTime)
	t.Log(result.CrackTimeDisplay)
	t.Log(result.MatchSequence)
}
