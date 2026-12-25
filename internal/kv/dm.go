package kv

import (
	"context"
	_ "embed"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

//go:embed scripts/dm.lua
var dmSrc string

var dmScript = redis.NewScript(dmSrc)

const DMMergedTTL = 24 * time.Hour

func DMSlotKey(groupID, userID int64) string {
	return "mdm:dm:" + strconv.FormatInt(groupID, 10) + ":" + strconv.FormatInt(userID, 10)
}

func DMCountKey(groupID, userID int64) string {
	return "mdm:dm:n:" + strconv.FormatInt(groupID, 10) + ":" + strconv.FormatInt(userID, 10)
}

func (s *Store) ReserveDM(ctx context.Context, groupID, userID int64, window time.Duration) (bool, int, error) {
	raw, err := dmScript.Run(ctx, s.c, []string{DMSlotKey(groupID, userID), DMCountKey(groupID, userID)},
		window.Milliseconds(), DMMergedTTL.Milliseconds()).Int64Slice()
	if err != nil {
		return false, 0, err
	}
	if len(raw) != 2 {
		return false, 0, fmt.Errorf("dm.lua: unexpected reply %v", raw)
	}
	return raw[0] == 1, int(raw[1]), nil
}
