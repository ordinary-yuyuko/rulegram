package material

const (
	JoinByRequest    = "join_request"
	JoinByInviteLink = "invite_link"
	JoinByAdded      = "added"
	JoinBySelf       = "self"
)

func JoinMethod(j Join) string {
	// 入群申请必须最先判断：申请被批准时 From 是批准的群管理员、invite_link 也可能有值，
	// 排在后面会被当成「被群管理员拉进来」，默认设置下就被排除了。
	if j.ViaJoinRequest {
		return JoinByRequest
	}
	if j.InviteLink != nil || j.ViaChatFolderInviteLink {
		return JoinByInviteLink
	}
	if j.Actor.ID != j.Member.ID {
		return JoinByAdded
	}
	return JoinBySelf
}
