package material

import (
	"strconv"
	"strings"
)

func MessageLink(chat Chat, messageID int) string {
	id := strconv.Itoa(messageID)
	if chat.Username != nil && *chat.Username != "" {
		return "https://t.me/" + *chat.Username + "/" + id
	}
	if chat.Type == "supergroup" {
		if rest, ok := strings.CutPrefix(strconv.FormatInt(chat.ID, 10), "-100"); ok {
			return "https://t.me/c/" + rest + "/" + id
		}
	}
	return ""
}
