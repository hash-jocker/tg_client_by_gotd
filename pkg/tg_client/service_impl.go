package tg_client

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

type TgClientImpl struct {
	client         *telegram.Client
	peerByUsername map[string]tg.InputPeerClass
	TaskConsumer   func()
}

func NewTgClient(
	client *telegram.Client,
) *TgClientImpl {
	return &TgClientImpl{
		client:         client,
		peerByUsername: make(map[string]tg.InputPeerClass),
	}
}

func (c *TgClientImpl) Run() error {
	err := c.client.Run(context.Background(), func(ctx context.Context) error {
		needAuth, err := c.needAuth(ctx)
		if err != nil {
			return err
		}
		if needAuth {
			_, err := c.auth(ctx)
			if err != nil {
				return err
			}
		}
		user, err := c.client.Self(ctx)
		if err != nil {
			return err
		}
		log.Printf("登录成功, 用户ID: %d, 用户名: %s", user.ID, user.FirstName+" "+user.LastName)
		c.TaskConsumer()
		select {}
	})
	if err != nil {
		return err
	}
	return nil
}

func (c *TgClientImpl) SetTaskConsumer(taskConsumer func()) {
	c.TaskConsumer = taskConsumer
}

// 发送登录验证码
func (c *TgClientImpl) SendCode(ctx context.Context, phone string) (string, error) {
	var code *tg.AuthSentCode
	codeIf, err := c.client.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
	if err != nil {
		return "", err
	}
	ok := false
	code, ok = codeIf.(*tg.AuthSentCode)
	if !ok {
		return "", fmt.Errorf("类型断言失败: %T", codeIf)
	}
	return code.PhoneCodeHash, nil
}

// 登录并获取用户信息
func (c *TgClientImpl) SignInAndGetSelf(ctx context.Context, phone, code string, twoFAPassword string, phoneCodeHash string) (*tg.User, error) {
	var me *tg.User
	_, err := c.client.Auth().SignIn(ctx, phone, code, phoneCodeHash)
	if err != nil {
		// 判断是否需要 2FA
		if errors.Is(err, auth.ErrPasswordAuthNeeded) {
			// 这里同样要捕获错误
			if _, err = c.client.Auth().Password(ctx, twoFAPassword); err != nil {
				return nil, auth.ErrPasswordAuthNeeded
			}
		} else {
			return nil, err
		}
	}
	me, err = c.client.Self(ctx)
	if err != nil {
		return nil, err
	}
	return me, nil
}

// 根据用户名获取输入Peer
func (c *TgClientImpl) ResolvePeerFromUsername(ctx context.Context, username string) (tg.InputPeerClass, error) {
	peer, ok := c.peerByUsername[username]
	if ok {
		log.Printf("从缓存中获取到输入Peer: %v", peer)
		return peer, nil
	}
	var result tg.InputPeerClass
	res, err := c.client.API().ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{
		Username: username,
	})
	if err != nil {
		return result, err
	}

	// 根据返回的 Peer 类型转换成 InputPeer
	switch peer := res.Peer.(type) {
	case *tg.PeerChannel:
		for _, chat := range res.Chats {
			if ch, ok := chat.(*tg.Channel); ok && ch.ID == peer.ChannelID {
				result = &tg.InputPeerChannel{
					ChannelID:  ch.ID,
					AccessHash: ch.AccessHash,
				}
			}
		}
	case *tg.PeerChat:
		for _, chat := range res.Chats {
			if ch, ok := chat.(*tg.Chat); ok && ch.ID == peer.ChatID {
				result = &tg.InputPeerChat{
					ChatID: ch.ID,
				}
			}
		}
	case *tg.PeerUser:
		for _, user := range res.Users {
			if u, ok := user.(*tg.User); ok && u.ID == peer.UserID {
				result = &tg.InputPeerUser{
					UserID:     u.ID,
					AccessHash: u.AccessHash,
				}
			}
		}
	}
	if result == nil {
		return result, errors.New("failed to resolve to input peer")
	}
	c.peerByUsername[username] = result
	log.Printf("缓存输入Peer: %v", c.peerByUsername)
	return result, nil
}

// 发送消息
func (c *TgClientImpl) SendMessage(ctx context.Context, message string, peer tg.InputPeerClass) error {
	_, err := c.client.API().MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{
		Peer:     peer,
		Message:  message,
		RandomID: rand.Int64(),
	})
	if d, ok := tgerr.AsFloodWait(err); ok {
		log.Printf("发送消息失败: %v, 等待时间: %v", err, d)
		time.Sleep(d)
		return c.SendMessage(ctx, message, peer)
	}
	return err
}

// ========================== 私有方法 ==========================
func (c *TgClientImpl) needAuth(ctx context.Context) (bool, error) {
	status, err := c.client.Auth().Status(ctx)
	if err != nil {
		return false, err
	}
	return !status.Authorized, nil
}
func (c *TgClientImpl) auth(ctx context.Context) (*tg.User, error) {
	log.Println("请输入手机号: ")
	reader := bufio.NewReader(os.Stdin)
	phone, _ := reader.ReadString('\n')
	phone = strings.TrimSpace(phone) // 去掉换行符
	codeHash, err := c.SendCode(ctx, phone)
	if err != nil {
		log.Printf("发送验证码失败: %v", err)
	}
	log.Println("请输入验证码: ")
	reader = bufio.NewReader(os.Stdin)
	code, _ := reader.ReadString('\n')
	code = strings.TrimSpace(code) // 去掉换行符
	me, err := c.SignInAndGetSelf(ctx, phone, code, "", codeHash)
	if err != nil {
		if err == auth.ErrPasswordAuthNeeded {
			log.Println("请输入2FA密码: ")
			reader = bufio.NewReader(os.Stdin)
			password, _ := reader.ReadString('\n')
			password = strings.TrimSpace(password) // 去掉换行符
			me, err = c.SignInAndGetSelf(ctx, phone, code, password, codeHash)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, err
		}
	}
	return me, nil
}
