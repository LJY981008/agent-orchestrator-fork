package cli

// ladoJSONRefused lists the LADO commands that do not take the global --json
// flag, each with the reason. They hand LADO one submission and print one
// confirmation line, or pass every argument on, so there is no value to print.
// The LADO commands that answer with data use bindJSON instead.
var ladoJSONRefused = map[string]string{
	"ao lado browser":                 "it passes every argument to the Playwright CLI",
	"ao lado heavy":                   "it passes every argument to the command it runs in a turn",
	"ao lado plan submit":             ladoJSONRefusedSubmit,
	"ao lado plan critique submit":    ladoJSONRefusedSubmit,
	"ao lado part-review submit":      ladoJSONRefusedSubmit,
	"ao lado completion submit":       ladoJSONRefusedSubmit,
	"ao lado selfwatch report":        ladoJSONRefusedSubmit,
	"ao lado knowledge write":         ladoJSONRefusedSubmit,
	"ao lado knowledge archive":       ladoJSONRefusedSubmit,
	"ao lado knowledge merge":         ladoJSONRefusedSubmit,
	"ao lado knowledge restore":       ladoJSONRefusedSubmit,
	"ao lado knowledge confirm":       ladoJSONRefusedSubmit,
	"ao lado knowledge garden-report": ladoJSONRefusedSubmit,
}

const ladoJSONRefusedSubmit = "it hands LADO one submission and prints one confirmation line"

func init() {
	for path, reason := range ladoJSONRefused {
		jsonRefused[path] = reason
	}
}
