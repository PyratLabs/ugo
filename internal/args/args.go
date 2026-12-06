package args

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/PyratLabs/ugo/internal/config"
)

// Validate checks a single argument value against its validation rules.
// Returns nil if the argument is valid or has no rules.
func Validate(arg config.Argument, value string) error {
	if len(arg.Exclude) > 0 {
		if err := validateExclude(arg, value); err != nil {
			return err
		}
	}

	if len(arg.Values) > 0 {
		if err := validateEnum(arg.Name, arg.Values, value); err != nil {
			return err
		}
	}

	if arg.Match != "" {
		if err := validateMatch(arg.Name, arg.Match, value); err != nil {
			return err
		}
	}

	// A match-constrained argument promises its accepted values are safe to
	// expand unquoted into "sh -c". Globs match on-disk names (which may
	// contain metacharacters) and permissive regexes accept them too, so
	// enforce the shell-safety of the value itself. Enum values are exempt:
	// the config author wrote them, and the config is already trust-gated.
	// "raw: true" opts out for configs that intentionally pass shell text.
	if !arg.Raw && len(arg.Values) == 0 && arg.Match != "" && !ShellSafe(value) {
		if value == "" {
			return fmt.Errorf("argument '%s': empty value would drop a word from the command; set 'raw: true' to allow it", arg.Name)
		}
		return fmt.Errorf("argument '%s': value %q contains shell metacharacters; tighten the pattern or set 'raw: true'", arg.Name, value)
	}

	return nil
}

// ShellSafe reports whether value can be expanded unquoted into a shell
// script without changing its structure: letters, digits, and a small set of
// inert punctuation only — no whitespace, quotes, operators, substitutions,
// or control characters.
func ShellSafe(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("_.@%+=:,/-", r):
		default:
			return false
		}
	}
	return true
}

func validateExclude(arg config.Argument, actual string) error {
	// A full matched path is excluded when the name help shows for it is.
	if slices.Contains(arg.Exclude, actual) ||
		IsGlob(arg.Match) && slices.Contains(arg.Exclude, displayName(arg.Match, actual)) {
		return fmt.Errorf("argument '%s': value %q is not allowed", arg.Name, actual)
	}
	return nil
}

func validateEnum(name string, values []string, actual string) error {
	if slices.Contains(values, actual) {
		return nil
	}
	return fmt.Errorf("argument '%s': value %q not in allowed values: %s", name, actual, values)
}

func validateMatch(name string, pattern string, actual string) error {
	if IsGlob(pattern) {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return fmt.Errorf("argument '%s': invalid glob pattern %q: %w", name, pattern, err)
		}
		// Accept the matched path itself, or the display name shown in help
		// (directory name for directory globs, basename without extension
		// otherwise) — validation and help must agree on what a value means.
		if slices.Contains(matches, actual) || slices.Contains(GlobMatches(pattern, nil), actual) {
			return nil
		}
		return fmt.Errorf("argument '%s': no file matching pattern %q found for value %q", name, pattern, actual)
	}

	// Wrap in a non-capturing group before anchoring so the ^ and $ bind the
	// whole pattern. Without the group, a top-level alternation like "dev|prod"
	// would anchor as "^dev|prod$" = "(^dev)|(prod$)", letting a value such as
	// "dev; rm -rf ~" satisfy the "^dev" branch and bypass validation.
	pattern = "^(?:" + pattern + ")$"
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("argument '%s': invalid regex pattern %q: %w", name, pattern, err)
	}
	if !re.MatchString(actual) {
		return fmt.Errorf("argument '%s': value %q does not match pattern %q", name, actual, pattern)
	}

	return nil
}

func IsGlob(pattern string) bool {
	for _, c := range pattern {
		if c == '*' || c == '?' {
			return true
		}
	}
	return false
}

func stripExt(name string) string {
	ext := filepath.Ext(name)
	if ext != "" {
		return name[:len(name)-len(ext)]
	}
	return name
}

func isDirGlob(pattern string) bool {
	dir := filepath.Dir(pattern)
	for _, c := range dir {
		if c == '*' || c == '?' {
			return true
		}
	}
	return false
}

// displayName is the name help shows for glob match m: the directory name
// for directory globs, the basename without extension otherwise.
func displayName(pattern, m string) string {
	if isDirGlob(pattern) {
		return filepath.Base(filepath.Dir(m))
	}
	return stripExt(filepath.Base(m))
}

// ArgNames extracts argument names for usage display and error messages
func ArgNames(args []config.Argument) []string {
	names := make([]string, len(args))
	for i, a := range args {
		names[i] = a.Name
	}
	return names
}

// ValidateArgs validates all arguments in order
func ValidateArgs(arguments []config.Argument, values []string) []error {
	var errs []error
	for i, arg := range arguments {
		if i >= len(values) {
			break
		}
		if err := Validate(arg, values[i]); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// ArgMap builds a name-to-value map for template expansion
func ArgMap(arguments []config.Argument, values []string) map[string]string {
	m := make(map[string]string)
	for i, arg := range arguments {
		if i < len(values) {
			m[arg.Name] = values[i]
		}
	}
	return m
}

// GlobMatches returns the list of display names from a glob pattern,
// filtered to exclude any values in the exclude list.
func GlobMatches(pattern string, exclude []string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return nil
	}

	excludeSet := make(map[string]bool, len(exclude))
	for _, v := range exclude {
		excludeSet[v] = true
	}

	seen := make(map[string]bool)
	var names []string
	for _, m := range matches {
		name := displayName(pattern, m)
		if excludeSet[name] || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}
