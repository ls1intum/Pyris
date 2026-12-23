package tutor

import (
	"bytes"
	"embed"
	"strings"
	"text/template"
)

// These are the Python service's prompts translated to text/template. Parse
// them once, keeping the original whitespace used in the model's cache prefix.
//
//go:embed prompts/*.gotmpl
var promptFiles embed.FS

type promptData map[string]any

var prompts = loadPrompts()

func loadPrompts() *template.Template {
	set := template.New("prompts").Option("missingkey=error").Funcs(template.FuncMap{
		"asData": asData,
		"asInt":  func(value float64) int { return int(value) },
		"withHeading": func(data promptData, heading string) promptData {
			return promptData{"episode": data["episode"], "heading": heading}
		},
	})
	files, err := promptFiles.ReadDir("prompts")
	if err != nil {
		panic(err)
	}
	for _, file := range files {
		content, err := promptFiles.ReadFile("prompts/" + file.Name())
		if err != nil {
			panic(err)
		}
		name := strings.TrimSuffix(file.Name(), ".gotmpl")
		text := string(content)
		switch name {
		case "citation_label_prompt", "rewriting_problem_statement",
			"rewriting_consistency", "inconsistency_solver", "inconsistency_prettify", "competency_extraction":
			// These came from Python str.format prompts, which keep the final newline.
		default:
			// These templates omit the file's final newline on the wire.
			text = strings.TrimSuffix(text, "\n")
		}
		template.Must(set.New(name).Parse(text))
	}
	return set
}

func renderPrompt(name string, data promptData) string {
	var result bytes.Buffer
	if err := prompts.ExecuteTemplate(&result, name, data); err != nil {
		// All model prompts and template arguments are set by this package.
		panic(err)
	}
	return result.String()
}

func asData(text, tag string) string {
	text = strings.ReplaceAll(text, "</"+tag, "<\\/"+tag)
	return "<" + tag + ">\n" + text + "\n</" + tag + ">"
}

func customInstructions(text string) string {
	if text == "" {
		return ""
	}
	return "\n# Instructions from the course instructors\n" +
		"The instructors of this course added the following instructions for this course or exercise.\n" +
		"Follow them closely. If they conflict with the general guidance above, the instructors'\n" +
		"instructions take precedence.\n" +
		"<instructor_instructions>\n" + text + "\n</instructor_instructions>\n"
}
