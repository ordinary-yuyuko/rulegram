//go:build integration

package app_test

import (
	"testing"

	"github.com/ordinary-yuyuko/rulegram/internal/testutil"
)

// StartApp's Telegram client fails the test on any request to a host other than faketg, so a clean
// login here proves the bot never talks to api.telegram.org.
func TestTelegramOnlyConfiguredEndpoint(t *testing.T) {
	env := testutil.StartApp(t, testutil.AppOptions{})
	login(t, env, env.Client, rootID)
	for _, m := range []string{"getMe", "deleteWebhook", "getUpdates", "sendMessage", "editMessageText", "answerCallbackQuery"} {
		if len(env.TG.WaitFor(m, 1, waitTimeout)) == 0 {
			t.Errorf("faketg never received %s", m)
		}
	}
}
