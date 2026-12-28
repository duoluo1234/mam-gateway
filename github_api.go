package main

import (
	"os"
	"strings"
)

// githubAPIToken optionally raises GitHub API rate limits. Tokens are read
// from the environment instead of command-line flags so they do not appear in
// process listings.
func githubAPIToken() string {
	for _, key := range []string{"MAM_GITHUB_TOKEN", "GITHUB_TOKEN"} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
	}
	return ""
}
