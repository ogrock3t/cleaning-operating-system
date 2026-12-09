package config

import (
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
)

type Config struct {
	PushSubject      string
	HTTPAddr         string
	PublicURL        *url.URL
	DatabaseURL      string
	KafkaBrokers     []string
	ReportsPerMinute int
	AdminLogin       string
	AdminPassword    string
	LocalDemo        bool
	DemoData         bool
	DemoPassword     string
}

func Load() (Config, error) {
	httpAddr := env("CLEANOPS_HTTP_ADDR", ":8080")
	if !validAddress(httpAddr, false) {
		return Config{}, fmt.Errorf("CLEANOPS_HTTP_ADDR must have a valid listen port")
	}

	publicURL, err := url.Parse(env("CLEANOPS_PUBLIC_URL", "http://localhost:8080"))
	if err != nil || publicURL.Hostname() == "" || publicURL.User != nil ||
		(publicURL.Scheme != "http" && publicURL.Scheme != "https") ||
		(publicURL.Path != "" && publicURL.Path != "/") ||
		publicURL.ForceQuery || publicURL.RawQuery != "" || publicURL.Fragment != "" {
		return Config{}, fmt.Errorf("CLEANOPS_PUBLIC_URL must be an HTTP or HTTPS origin")
	}

	databaseURL, err := databaseURL()
	if err != nil {
		return Config{}, err
	}

	brokers := strings.Split(env("CLEANOPS_KAFKA_BROKERS", "localhost:9092"), ",")
	for i, broker := range brokers {
		brokers[i] = strings.TrimSpace(broker)
		if !validAddress(brokers[i], true) {
			return Config{}, fmt.Errorf("CLEANOPS_KAFKA_BROKERS must contain host:port addresses")
		}
	}
	reportsPerMinute, err := strconv.Atoi(env("CLEANOPS_REPORTS_PER_MINUTE", "60"))
	if err != nil || reportsPerMinute < 1 || reportsPerMinute > 10000 {
		return Config{}, fmt.Errorf("CLEANOPS_REPORTS_PER_MINUTE must be between 1 and 10000")
	}

	demoData, err := strconv.ParseBool(env("CLEANOPS_DEMO_DATA", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("CLEANOPS_DEMO_DATA must be a boolean")
	}
	host := publicURL.Hostname()
	localDemo := demoData && (host == "localhost" || net.ParseIP(host).IsLoopback())

	adminLogin := os.Getenv("CLEANOPS_ADMIN_LOGIN")
	adminPassword := os.Getenv("CLEANOPS_ADMIN_PASSWORD")
	if adminLogin != "" || adminPassword != "" {
		if !account.ValidLogin(adminLogin) {
			return Config{}, fmt.Errorf("CLEANOPS_ADMIN_LOGIN must be a valid lowercase login or email")
		}
		shortDemoPassword := localDemo && adminLogin == account.DemoAdminLogin && adminPassword == account.DemoAdminPassword
		if !shortDemoPassword && !validPassword(adminPassword) {
			return Config{}, fmt.Errorf("CLEANOPS_ADMIN_PASSWORD must contain 12 to 128 characters")
		}
	}

	demoPassword := os.Getenv("CLEANOPS_DEMO_PASSWORD")
	if demoData && !(localDemo && demoPassword == account.DemoCleanerPassword) && !validPassword(demoPassword) {
		return Config{}, fmt.Errorf("CLEANOPS_DEMO_PASSWORD must contain 12 to 128 characters")
	}

	pushSubject := env("CLEANOPS_PUSH_SUBJECT", "mailto:admin@example.com")
	subjectURL, subjectErr := url.Parse(pushSubject)
	if subjectErr != nil || subjectURL.User != nil || (subjectURL.Scheme != "mailto" && subjectURL.Scheme != "https") {
		return Config{}, fmt.Errorf("CLEANOPS_PUSH_SUBJECT must be a mailto contact or HTTPS URL")
	}
	if subjectURL.Scheme == "mailto" {
		if _, err := mail.ParseAddress(subjectURL.Opaque); err != nil {
			return Config{}, fmt.Errorf("CLEANOPS_PUSH_SUBJECT must contain a valid email address")
		}
	} else if subjectURL.Hostname() == "" {
		return Config{}, fmt.Errorf("CLEANOPS_PUSH_SUBJECT must contain an HTTPS host")
	}
	return Config{
		HTTPAddr: httpAddr, PushSubject: pushSubject, PublicURL: publicURL, DatabaseURL: databaseURL, KafkaBrokers: brokers,
		ReportsPerMinute: reportsPerMinute,
		AdminLogin:       adminLogin, AdminPassword: adminPassword, LocalDemo: localDemo, DemoData: demoData, DemoPassword: demoPassword,
	}, nil
}

func databaseURL() (string, error) {
	address := net.JoinHostPort(env("CLEANOPS_DB_HOST", "localhost"), env("CLEANOPS_DB_PORT", "5432"))
	if !validAddress(address, true) {
		return "", fmt.Errorf("CLEANOPS_DB_HOST and CLEANOPS_DB_PORT must form a valid address")
	}

	password := os.Getenv("CLEANOPS_DB_PASSWORD")
	if password == "" {
		return "", fmt.Errorf("CLEANOPS_DB_PASSWORD is required")
	}

	sslMode := env("CLEANOPS_DB_SSLMODE", "disable")
	switch sslMode {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
	default:
		return "", fmt.Errorf("CLEANOPS_DB_SSLMODE is invalid")
	}

	database := env("CLEANOPS_DB_NAME", "cleanops")
	user := env("CLEANOPS_DB_USER", "cleanops")
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     address,
		Path:     "/" + database,
		RawPath:  "/" + url.PathEscape(database),
		RawQuery: url.Values{"sslmode": {sslMode}}.Encode(),
	}
	return dsn.String(), nil
}

func validAddress(address string, requireHost bool) bool {
	host, portText, err := net.SplitHostPort(address)
	if err != nil || (requireHost && host == "") || strings.ContainsAny(host, " /?#@\t\r\n") {
		return false
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	return err == nil && port > 0
}

func validPassword(password string) bool {
	length := utf8.RuneCountInString(password)
	return utf8.ValidString(password) && length >= 12 && length <= 128
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
