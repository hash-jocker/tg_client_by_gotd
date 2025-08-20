package main

import (
	"context"
	"log"
	"tg_client/pkg/msg_handler"
	"tg_client/pkg/tg_client"
	"time"

	"github.com/gotd/td/telegram"
)

var (
	app_id   = 2040
	app_hash = "b18441a1ff607e10a989891a5462e627"
)

func main() {
	taskPublisher := func(msg msg_handler.SimpleMsg) {

		log.Println("taskPublisher")
	}
	tgClient := tg_client.NewTgClient(
		telegram.NewClient(app_id, app_hash, telegram.Options{
			UpdateHandler: msg_handler.NewMsgHandler(taskPublisher, nil),
			SessionStorage: &telegram.FileSessionStorage{
				Path: "./session.json",
			},
		}),
	)
	taskConsumer := func() {
		for {
			log.Println("taskConsumer")
			peer, err := tgClient.ResolvePeerFromUsername(context.Background(), "CHNNNZ")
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
	tgClient.SetTaskConsumer(taskConsumer)
	err := tgClient.Run()

	if err != nil {
		log.Fatalf("tgClient.Run error: %v", err)
	}

}
