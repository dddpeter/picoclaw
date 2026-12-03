// Package providers is a compatibility facade: re-exports pkg/providers/oauth types and constructors under the historic root-package import path. The implementations live in pkg/providers/oauth — new code should import that package directly; this facade exists so external configs / plugins with the old import path keep compiling and is not extended with new symbols.

package providers

import (
	oauthprovider "github.com/dddpeter/limulus/pkg/providers/oauth"
)

type (
	AntigravityProvider  = oauthprovider.AntigravityProvider
	AntigravityModelInfo = oauthprovider.AntigravityModelInfo
	ClaudeProvider       = oauthprovider.ClaudeProvider
	CodexProvider        = oauthprovider.CodexProvider
)

func NewAntigravityProvider() *AntigravityProvider {
	return oauthprovider.NewAntigravityProvider()
}

func NewClaudeProviderWithTokenSource(token string, tokenSource func() (string, error)) *ClaudeProvider {
	return oauthprovider.NewClaudeProviderWithTokenSource(token, tokenSource)
}

func NewCodexProviderWithTokenSource(
	token, accountID string, tokenSource func() (string, string, error),
) *CodexProvider {
	return oauthprovider.NewCodexProviderWithTokenSource(token, accountID, tokenSource)
}

func FetchAntigravityProjectID(accessToken string) (string, error) {
	return oauthprovider.FetchAntigravityProjectID(accessToken)
}

func FetchAntigravityModels(accessToken, projectID string) ([]AntigravityModelInfo, error) {
	return oauthprovider.FetchAntigravityModels(accessToken, projectID)
}

func createClaudeTokenSource() func() (string, error) {
	return oauthprovider.CreateClaudeTokenSource(getCredential)
}

func createCodexTokenSource() func() (string, string, error) {
	return oauthprovider.CreateCodexTokenSource()
}
