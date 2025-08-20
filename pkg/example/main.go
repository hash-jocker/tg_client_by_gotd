package main

import (
	"context"
	"log"
	"tg_client_by_gotd/pkg/msg_handler"
	"tg_client_by_gotd/pkg/tg_client"
	"time"

	"github.com/gotd/td/telegram"
)

var (
	app_id   = 2040
	app_hash = "b18441a1ff607e10a989891a5462e627"
)

func main() {
	//消息驱动任务
	eventConsumer := func(msg msg_handler.SimpleMsg) {

		log.Println("eventConsumer")
	}
	tgClient := tg_client.NewTgClient(
		telegram.NewClient(app_id, app_hash, telegram.Options{
			UpdateHandler: msg_handler.NewMsgHandler(eventConsumer, nil),
			SessionStorage: &telegram.FileSessionStorage{
				Path: "./session.json",
			},
		}),
	)

	//作业运行器
	jobRunner := func() {
		for {
			log.Println("jobRunner")
			peer, err := tgClient.ResolvePeerFromUsername(context.Background(), "")
			if err != nil {
				log.Printf("tgClient.ResolvePeerFromUsername error: %v", err)
				return
			}
			err = tgClient.SendMessage(context.Background(), "Hello, world!", peer)
			if err != nil {
				log.Printf("tgClient.SendMessage error: %v", err)
				return
			}
			time.Sleep(10 * time.Second)
		}
	}
	tgClient.SetJobRunner(jobRunner)
	err := tgClient.Run()

	if err != nil {
		log.Fatalf("tgClient.Run error: %v", err)
	}

}
