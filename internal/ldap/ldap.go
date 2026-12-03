// Package ldap provides a small client used to search users in an LDAP
// directory (Active Directory or RFC 2307 style servers) so they can be
// imported into OpenUEM.
package ldap

import (
	"crypto/tls"
	"fmt"
	"strings"

	"github.com/go-ldap/ldap/v3"
)

// Settings mirrors the LDAP configuration stored in the Authentication entity.
type Settings struct {
	Server     string
	Port       int
	UseTLS     bool
	SkipVerify bool
	BindDN     string
	BindPassword string
	BaseDN     string
	UserFilter string
}

// User is a single directory entry mapped to OpenUEM user fields.
type User struct {
	UID   string
	Name  string
	Email string
	Phone string
	DN    string
}

func (s Settings) address() string {
	return fmt.Sprintf("%s:%d", s.Server, s.Port)
}

// connect dials the server and binds with the service account.
func (s Settings) connect() (*ldap.Conn, error) {
	if s.Server == "" {
		return nil, fmt.Errorf("LDAP server is not configured")
	}

	var conn *ldap.Conn
	var err error

	if s.UseTLS {
		//nolint:staticcheck // InsecureSkipVerify is an explicit administrator choice for self-signed AD certificates
		conn, err = ldap.DialTLS("tcp", s.address(), &tls.Config{InsecureSkipVerify: s.SkipVerify, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = ldap.DialURL(fmt.Sprintf("ldap://%s", s.address()))
	}
	if err != nil {
		return nil, fmt.Errorf("could not connect to LDAP server: %w", err)
	}

	if s.BindDN != "" {
		if err := conn.Bind(s.BindDN, s.BindPassword); err != nil {
			conn.Close()
			return nil, fmt.Errorf("could not bind with the provided service account: %w", err)
		}
	}

	return conn, nil
}

// TestConnection verifies that the server is reachable and the bind credentials are valid.
func TestConnection(s Settings) error {
	conn, err := s.connect()
	if err != nil {
		return err
	}
	conn.Close()
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// SearchUsers looks up user entries in the directory and maps them to OpenUEM users.
// The filter combines the configured user filter with an optional free-text search.
func SearchUsers(s Settings, search string, sizeLimit int) ([]User, error) {
	conn, err := s.connect()
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if s.BaseDN == "" {
		return nil, fmt.Errorf("LDAP base DN is not configured")
	}

	filter := s.UserFilter
	if filter == "" {
		// Matches both AD users and inetOrgPerson entries, objectClass matching
		// considers the class hierarchy in both AD and OpenLDAP.
		filter = "(objectClass=person)"
	}

	if search != "" {
		escaped := ldap.EscapeFilter(search)
		filter = fmt.Sprintf("(&%s(|(sAMAccountName=*%s*)(uid=*%s*)(cn=*%s*)(displayName=*%s*)(mail=*%s*)))", filter, escaped, escaped, escaped, escaped, escaped)
	}

	attributes := []string{"sAMAccountName", "uid", "displayName", "cn", "mail", "telephoneNumber", "distinguishedName"}

	if sizeLimit <= 0 {
		sizeLimit = 500
	}

	req := ldap.NewSearchRequest(
		s.BaseDN,
		ldap.ScopeWholeSubtree,
		ldap.NeverDerefAliases,
		sizeLimit,
		0,
		false,
		filter,
		attributes,
		nil,
	)

	res, err := conn.Search(req)
	if err != nil {
		return nil, fmt.Errorf("LDAP search failed: %w", err)
	}

	users := []User{}
	for _, entry := range res.Entries {
		uid := firstNonEmpty(entry.GetAttributeValue("sAMAccountName"), entry.GetAttributeValue("uid"))
		if uid == "" {
			continue
		}

		users = append(users, User{
			UID:   uid,
			Name:  firstNonEmpty(entry.GetAttributeValue("displayName"), entry.GetAttributeValue("cn"), uid),
			Email: entry.GetAttributeValue("mail"),
			Phone: entry.GetAttributeValue("telephoneNumber"),
			DN:    entry.DN,
		})
	}

	return users, nil
}
