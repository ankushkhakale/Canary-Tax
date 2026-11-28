package policy

// ProtectedLabels are critical incident-response labels that CanaryTax must never drop.
var ProtectedLabels = map[string]bool{
	"__name__":    true,
	"job":         true,
	"instance":    true,
	"service":     true,
	"env":         true,
	"namespace":   true,
	"pod":         true,
	"status_code": true,
	"http_method": true,
	"level":       true,
	"le":          true,
	"quantile":    true,
	"handler":     true,
	"method":      true,
	"code":        true,
}

func IsProtected(label string) bool {
	return ProtectedLabels[label]
}
