package msg_handler

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/patrickmn/go-cache"
)

type MsgHandlerImpl struct {
	msgCache      *cache.Cache
	taskPublisher func(msg SimpleMsg)
	focusChats    []int64
}

func NewMsgHandler(
	taskPublisher func(msg SimpleMsg),
	focusChats []int64,
) *MsgHandlerImpl {
	return &MsgHandlerImpl{
		msgCache:      cache.New(10*time.Minute, 1*time.Minute),
		focusChats:    focusChats,
		taskPublisher: taskPublisher,
	}
}

// ===== 精简模型 =====

type MsgKind uint8

const (
	KindPrivate MsgKind = iota
	KindGroup
	KindChannel
)

type SimpleMsg struct {
	Kind         MsgKind
	ChatID       int64  // 私聊=对端userID；群/频道=chat/channel ID
	ChatName     string // 群/频道名（私聊时可填对端昵称，拿不到就空）
	MessageID    int64  // 消息ID
	SenderUserID int64  // 发送者用户ID（频道贴文没有具体用户则为0）
	SenderName   string // 发送者名（拿不到就空；频道贴文可为空或用频道名）
	ReplyToMsgID int64  // 回复消息ID
	ReplyToUser  int64  // 群里“回复某人”的目标用户ID（否则 nil）
	Time         time.Time
	Content      string
}

func (h *MsgHandlerImpl) Handle(ctx context.Context, up tg.UpdatesClass) error {
	var out []SimpleMsg
	switch u := up.(type) {
	case *tg.Updates:
		userNames, chatNames := indexNames(u.Users, u.Chats)
		for _, upd := range u.Updates {
			log.Println(upd)
			out = append(out, h.fromUpdate(upd, userNames, chatNames)...)
		}
	case *tg.UpdateShort:
		out = append(out, h.fromUpdate(u.Update, nil, nil)...)
	}
	for i := range out {
		// 如果后续还要保留修改，建议用引用
		m := &out[i]

		// 1) 记住“这条消息由谁发送”
		h.putSender(m.ChatID, m.MessageID, m.SenderUserID)

		// 2) 仅当没拿到被回复的人，但拿到了被回复的消息ID时，尝试用缓存补齐
		if m.ReplyToUser == 0 && m.ReplyToMsgID != 0 {
			if originUserID := h.findReplyOrigin(m.ChatID, m.ReplyToMsgID); originUserID != 0 {
				m.ReplyToUser = originUserID
			}
		}

		fmt.Printf(
			"kind: %s, 发送者: %s, 聊天ID: %d, 聊天名: %s, 消息ID: %d, 发送者用户ID: %d, 回复消息ID: %d, 回复用户ID: %d, 时间: %s\n内容: %s\n",
			typeByKind(m.Kind), m.SenderName, m.ChatID, m.ChatName,
			m.MessageID, m.SenderUserID, m.ReplyToMsgID, m.ReplyToUser,
			m.Time.Format("2006-01-02 15:04:05"), m.Content,
		)
		h.taskPublisher(*m)
	}
	return nil
}

func typeByKind(kind MsgKind) string {
	switch kind {
	case KindPrivate:
		return "私聊"
	case KindGroup:
		return "群"
	case KindChannel:
		return "频道"
	}
	return "未知"
}
func (h *MsgHandlerImpl) fromUpdate(
	upd tg.UpdateClass,
	userNames map[int64]string,
	chatNames map[int64]string,
) (out []SimpleMsg) {
	switch x := upd.(type) {
	case *tg.UpdateNewMessage:
		if m, ok := x.Message.(*tg.Message); ok {
			if sm, ok := toSimpleFromMessage(m, userNames, chatNames); ok {
				out = append(out, sm)
			}
		}
	case *tg.UpdateNewChannelMessage:
		if m, ok := x.Message.(*tg.Message); ok {
			if sm, ok := toSimpleFromMessage(m, userNames, chatNames); ok {
				out = append(out, sm)
			}
		}
	}
	return
}

// --- toSimpleFromMessage：把 *tg.Message 的文本塞进 Content ---
func toSimpleFromMessage(
	m *tg.Message,
	userNames map[int64]string,
	chatNames map[int64]string,
) (SimpleMsg, bool) {
	var kind MsgKind
	var chatID int64
	var chatName string

	switch p := m.PeerID.(type) {
	case *tg.PeerUser:
		kind, chatID = KindPrivate, int64(p.UserID)
		chatName = lookupUserName(userNames, chatID)
	case *tg.PeerChat:
		kind, chatID = KindGroup, int64(p.ChatID)
		chatName = lookupChatName(chatNames, chatID)
	case *tg.PeerChannel:
		kind, chatID = KindChannel, int64(p.ChannelID)
		chatName = lookupChatName(chatNames, chatID)
	default:
		return SimpleMsg{}, false
	}

	var senderID int64
	var senderName string
	if f, ok := m.FromID.(*tg.PeerUser); ok {
		senderID = int64(f.UserID)
		senderName = lookupUserName(userNames, senderID)
	}

	var replyToUserID int64
	var replyToMsgID int64

	if m.ReplyTo != nil {
		if hdr, ok := m.ReplyTo.(*tg.MessageReplyHeader); ok {
			if hdr.ReplyToMsgID != 0 {
				replyToMsgID = int64(hdr.ReplyToMsgID)
			}
			if hdr.ReplyToPeerID != nil {
				if rp, ok := hdr.ReplyToPeerID.(*tg.PeerUser); ok {
					replyToUserID = int64(rp.UserID)
				}
			}
		}
	}

	return SimpleMsg{
		Kind:         kind,
		ChatID:       chatID,
		ChatName:     chatName,
		MessageID:    int64(m.ID),
		SenderUserID: senderID,
		SenderName:   senderName,
		ReplyToMsgID: replyToMsgID,
		ReplyToUser:  replyToUserID,
		Time:         time.Unix(int64(m.Date), 0),
		Content:      messageText(m), // <- 新增
	}, true
}

// ===== 名称索引 & 辅助 =====
func indexNames(users []tg.UserClass, chats []tg.ChatClass) (map[int64]string, map[int64]string) {
	u := make(map[int64]string, len(users))
	for _, uc := range users {
		if v, ok := uc.(*tg.User); ok {
			name := strings.TrimSpace(strings.Join([]string{v.FirstName, v.LastName}, " "))
			if name == "" {
				name = v.Username
			}
			u[int64(v.ID)] = name
		}
	}
	c := make(map[int64]string, len(chats))
	for _, cc := range chats {
		switch v := cc.(type) {
		case *tg.Chat:
			c[int64(v.ID)] = v.Title
		case *tg.Channel:
			c[int64(v.ID)] = v.Title
		}
	}
	return u, c
}

func lookupUserName(m map[int64]string, id int64) string {
	if m == nil {
		return ""
	}
	return m[id]
}
func lookupChatName(m map[int64]string, id int64) string {
	if m == nil {
		return ""
	}
	return m[id]
}

// --- 小工具：返回清洗后的文本/字幕 ---
func messageText(m *tg.Message) string {
	// 普通文本和媒体字幕都在 m.Message
	// 这里简单 Trim 一下；需要的话可以在此处理实体/表情等
	return strings.TrimSpace(m.Message)
}

func makeKey(chatID, msgID int64) string {
	b := make([]byte, 0, 40)
	b = strconv.AppendInt(b, chatID, 10)
	b = append(b, ':')
	b = strconv.AppendInt(b, msgID, 10)
	return string(b)
}

// 记住“这条消息由谁发送”
func (h *MsgHandlerImpl) putSender(chatID, msgID, sender int64) {
	if chatID == 0 || msgID == 0 || sender == 0 {
		return
	}
	// 仅当设置了关注列表且不在其中时，跳过
	if len(h.focusChats) > 0 {
		if !slices.Contains(h.focusChats, chatID) {
			return
		}
	}
	h.msgCache.SetDefault(makeKey(chatID, msgID), sender) // 使用默认 TTL
}

// 通过“被回复的消息ID”找“原作者”
func (h *MsgHandlerImpl) findReplyOrigin(chatID, replyMsgID int64) int64 {
	if chatID == 0 || replyMsgID == 0 {
		return 0
	}
	if v, ok := h.msgCache.Get(makeKey(chatID, replyMsgID)); ok {
		return v.(int64)
	}
	return 0
}
