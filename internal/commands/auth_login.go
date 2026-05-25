package commands

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/configuration"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// defaultLoginClientID matches the Keycloak client used by the Checkmarx One
// VS Code extension's OAuth flow. Confirmed via the official extension source
// (Checkmarx/ast-vscode-extension, packages/core/src/services/authService.ts).
// This client has localhost callbacks whitelisted across production tenants.
const defaultLoginClientID = "ide-integration"

func newAuthLoginCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate to Checkmarx One via browser-based OAuth",
		Long:  "Opens the default browser, walks the user through the Checkmarx One IAM login (including MFA), and saves the resulting refresh token so subsequent commands authenticate automatically.",
		Example: heredoc.Doc(`
			$ cx auth login --tenant my-tenant
			$ cx auth login --tenant my-tenant --client-id ast-app
			$ cx auth login --tenant my-tenant --no-browser
		`),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(`
				https://checkmarx.com/resource/documents/en/34965-68627-auth.html
			`),
		},
		RunE: runAuthLogin,
	}
	cmd.Flags().Int(params.LoginPortFlag, 0, params.LoginPortFlagUsage)
	cmd.Flags().Bool(params.LoginNoBrowserFlag, false, params.LoginNoBrowserFlagUsage)
	return cmd
}

func runAuthLogin(cmd *cobra.Command, _ []string) error {
	// cx auth login starts a new login session. The user's explicit --tenant /
	// --base-auth-uri flags must win over the realm URL embedded in any existing
	// API key's JWT claims — they may be logging into a different tenant than
	// their current credential is for.
	viper.Set(params.ApikeyOverrideFlag, true)

	realmURL, err := wrappers.GetRealmURL()
	if err != nil {
		return errors.Wrap(err, "failed to resolve IAM realm URL")
	}

	clientID := viper.GetString(params.AccessKeyIDConfigKey)
	if clientID == "" {
		clientID = defaultLoginClientID
	}

	port, _ := cmd.Flags().GetInt(params.LoginPortFlag)
	noBrowser, _ := cmd.Flags().GetBool(params.LoginNoBrowserFlag)

	tokens, err := wrappers.LoginWithPKCE(context.Background(), wrappers.PKCELoginOptions{
		RealmURL:    realmURL,
		ClientID:    clientID,
		Port:        port,
		OpenBrowser: !noBrowser,
	})
	if err != nil {
		return err
	}

	configPath, err := configuration.GetConfigFilePath()
	if err != nil {
		return errors.Wrap(err, "failed to resolve config file path")
	}
	if err := configuration.SafeWriteSingleConfigKeyString(configPath, params.AstAPIKey, tokens.RefreshToken); err != nil {
		return errors.Wrap(err, "failed to save refresh token to config file")
	}

	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "%s=%s\n", params.AstAPIKeyEnv, tokens.RefreshToken)
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Authenticated. Token saved to %s\n", configPath)
	return nil
}
