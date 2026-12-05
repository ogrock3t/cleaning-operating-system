package account

import "regexp"

const (
	DemoAdminLogin      = "admin@test.ru"
	DemoAdminPassword   = "admin"
	DemoCleanerLogin    = "cleaner@test.ru"
	DemoCleanerPassword = "cleaner"
)

var loginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]+(@[a-z0-9][a-z0-9.-]*\.[a-z0-9]+)?$`)

func ValidLogin(login string) bool {
	return len(login) >= 3 && len(login) <= 64 && loginPattern.MatchString(login)
}
