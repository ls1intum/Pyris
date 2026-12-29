package prompts

// This file loads and fills the templates.

import (
	"bytes"
	"embed"
	"strings"
	"text/template"
)

// promptFiles contains the templates.
//
//go:embed *.gotmpl
var promptFiles embed.FS

// Data contains the values for a template. A missing key is an error, because
// the model would read a prompt with a gap.
type Data map[string]any

// templates are read once at the start.
var templates = loadTemplates()

// loadTemplates reads all templates. A broken template stops the program at the
// start.
func loadTemplates() *template.Template {
	loaded := template.New("prompts").Option("missingkey=error").Funcs(template.FuncMap{
		"asData": asData,
		"asInt":  func(value float64) int { return int(value) },
		"withHeading": func(data Data, heading string) Data {
			return Data{"episode": data["episode"], "heading": heading}
		},
	})
	files, err := promptFiles.ReadDir(".")
	if err != nil {
		panic(err)
	}
	for _, file := range files {
		content, err := promptFiles.ReadFile(file.Name())
		if err != nil {
			panic(err)
		}
		name := strings.TrimSuffix(file.Name(), ".gotmpl")
		text := string(content)
		switch name {
		case "citation_label_prompt", "rewriting_problem_statement",
			"rewriting_consistency", "inconsistency_solver", "inconsistency_prettify", "competency_extraction":
			// These prompts are sent with the line feed at the end of the file.
		default:
			// All others are sent without it.
			text = strings.TrimSuffix(text, "\n")
		}
		template.Must(loaded.New(name).Parse(text))
	}
	return loaded
}

// Render returns a prompt. name is the name of the file without its ending. An
// unknown name or a missing value is a mistake in the code and causes a panic.
func Render(name string, data Data) string {
	var result bytes.Buffer
	if err := templates.ExecuteTemplate(&result, name, data); err != nil {
		panic(err)
	}
	return result.String()
}

// asData puts text that a user has written between tags. A tag inside of the
// text is changed, so that it cannot end the block and pretend to be an
// instruction.
func asData(text, tag string) string {
	text = strings.ReplaceAll(text, "</"+tag, "<\\/"+tag)
	return "<" + tag + ">\n" + text + "\n</" + tag + ">"
}

// CustomInstructions returns the part of a prompt with the instructions of the
// instructors, or an empty string without any.
func CustomInstructions(text string) string {
	if text == "" {
		return ""
	}
	return "\n# Instructions from the course instructors\n" +
		"The instructors of this course added the following instructions for this course or exercise.\n" +
		"Follow them closely. If they conflict with the general guidance above, the instructors'\n" +
		"instructions take precedence.\n" +
		"<instructor_instructions>\n" + text + "\n</instructor_instructions>\n"
}
