package store

import (
	"crypto/sha256"
	"encoding/base32"
	"strings"
)

var idEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

func CompanyID(ats, boardSlug string) string {
	return "c_" + digest(ats, boardSlug)
}

func JobID(companyID, externalID string) string {
	return "j_" + digest(companyID, externalID)
}

func digest(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return strings.ToLower(idEncoding.EncodeToString(sum[:]))[:20]
}
