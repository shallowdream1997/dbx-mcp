package zentao

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ErrInvalidParam marks caller-supplied values that must not be sent upstream.
var ErrInvalidParam = errors.New("invalid param")

var namePattern = regexp.MustCompile(`^[a-z][A-Za-z0-9]*$`)

// BuildPath builds a ZenTao PATH_INFO URL. ZenTao ignores business parameters
// sent in the query string, so every argument must be a path segment:
//
//	bug-browse-16-0-all-0-id_desc-355-100-1.json
func BuildPath(module, method string, args ...string) (string, error) {
	if !namePattern.MatchString(module) {
		return "", fmt.Errorf("%w: module %q", ErrInvalidParam, module)
	}
	if !namePattern.MatchString(method) {
		return "", fmt.Errorf("%w: method %q", ErrInvalidParam, method)
	}
	for _, arg := range args {
		if err := validateSegment(arg); err != nil {
			return "", err
		}
	}
	segments := make([]string, 0, len(args)+2)
	segments = append(segments, module, method)
	segments = append(segments, args...)
	return strings.Join(segments, "-") + ".json", nil
}

func validateSegment(segment string) error {
	if len(segment) > 128 {
		return fmt.Errorf("%w: segment too long", ErrInvalidParam)
	}
	if strings.ContainsAny(segment, "-/\\ \t\r\n?&#%+") {
		return fmt.Errorf("%w: illegal character in %q", ErrInvalidParam, segment)
	}
	if strings.Contains(segment, "..") || strings.HasPrefix(segment, ".") {
		return fmt.Errorf("%w: illegal segment %q", ErrInvalidParam, segment)
	}
	return nil
}

// ParseID validates a positive integer identifier.
func ParseID(value string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || id < 0 {
		return 0, fmt.Errorf("%w: id %q", ErrInvalidParam, value)
	}
	return id, nil
}

// Itoa is a tiny helper so callers do not import strconv for every argument.
func Itoa(value int) string { return strconv.Itoa(value) }
