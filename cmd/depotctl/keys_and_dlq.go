package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	depotgridv1 "depotgrid/gen/go/depotgrid/v1"
	"depotgrid/gen/go/depotgrid/v1/depotgridv1connect"
	"depotgrid/pkg/chunker"
	"depotgrid/pkg/outbox"
	"depotgrid/pkg/telemetry"

	"connectrpc.com/connect"
	"github.com/nats-io/nats.go"
	"google.golang.org/protobuf/proto"
)

func runKeygen(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	rpcURL := fs.String("rpc-url", "http://127.0.0.1:8503", "DepotService Connect-RPC base URL")
	listOnly := fs.Bool("list", false, "list active, grace, and retired signing keys")
	rotate := fs.Bool("rotate", false, "generate a new Ed25519 keypair and rotate keyring")
	keyID := fs.String("key-id", "", "new key ID when rotating (for example k2)")
	graceSec := fs.Int("grace-seconds", 3600, "grace window seconds for outgoing active key")
	retireID := fs.String("retire", "", "key ID to mark retired")
	outPath := fs.String("out", "", "file path to write new hex private key")
	opCode := fs.String("operator-code", "", "operator authorization code (or DEPOT_OPERATOR_CODE)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cli := depotgridv1connect.NewDepotServiceClient(&http.Client{Timeout: 10 * time.Second}, *rpcURL)
	if *listOnly {
		resp, err := cli.ListSigningKeys(ctx, connect.NewRequest(&depotgridv1.ListSigningKeysRequest{}))
		if err != nil {
			return err
		}
		for _, k := range resp.Msg.GetKeys() {
			fmt.Printf("key_id=%s status=%s activated_ms=%d grace_until_ms=%d retired_ms=%d\n",
				k.GetKeyId(), k.GetStatus(), k.GetActivatedAtUnixMs(), k.GetGraceUntilUnixMs(), k.GetRetiredAtUnixMs())
		}
		return nil
	}

	var newPub string
	if *rotate {
		if *keyID == "" || *outPath == "" {
			return fmt.Errorf("--rotate requires --key-id and --out")
		}
		pubHex, privHex, err := chunker.GenerateEd25519KeyPair()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(*outPath), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(*outPath, []byte(privHex+"\n"), 0o600); err != nil {
			return err
		}
		newPub = pubHex
	}

	rotReq := connect.NewRequest(&depotgridv1.RotateSigningKeyRequest{
		NewKeyId:        *keyID,
		NewPublicKeyHex: newPub,
		GraceSeconds:    int32(*graceSec),
		RetireKeyId:     *retireID,
	})
	rotReq.Header().Set(telemetry.HeaderOperatorCode, resolveOperatorCode(*opCode))
	resp, err := cli.RotateSigningKey(ctx, rotReq)
	if err != nil {
		return err
	}
	for _, k := range resp.Msg.GetKeys() {
		fmt.Printf("key_id=%s status=%s\n", k.GetKeyId(), k.GetStatus())
	}
	return nil
}

// RepairedOrderJSON defines the operator JSON format used by depotctl dlq-replay --fix-payload.
type RepairedOrderJSON struct {
	EventID      string   `json:"event_id"`
	OrderID      string   `json:"order_id"`
	AccountID    string   `json:"account_id"`
	GameIDs      []string `json:"game_ids"`
	CurrencyCode string   `json:"currency_code"`
	TotalCents   int64    `json:"total_cents"`
}

func runDLQReplay(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dlq-replay", flag.ContinueOnError)
	natsURL := fs.String("nats-url", "nats://127.0.0.1:8522", "NATS JetStream client URL")
	inspect := fs.Bool("inspect", false, "inspect pending messages on commerce.order.dlq.v1")
	injectPoison := fs.String("inject-poison-id", "", "publish a malformed poison-pill order event with this msg ID")
	msgID := fs.String("msg-id", "", "original msg ID to remove from DLQ and replay")
	fixPayload := fs.String("fix-payload", "", "path to repaired order JSON payload")
	if err := fs.Parse(args); err != nil {
		return err
	}

	nc, err := nats.Connect(*natsURL, nats.Timeout(5*time.Second))
	if err != nil {
		return err
	}
	defer nc.Close()

	js, err := nc.JetStream()
	if err != nil {
		return err
	}
	if err := outbox.EnsureJetStreamStreams(js); err != nil {
		return err
	}

	if *injectPoison != "" {
		msg := nats.NewMsg(outbox.SubjectOrders)
		msg.Header.Set(nats.MsgIdHdr, *injectPoison)
		msg.Data = []byte("corrupt-non-protobuf-poison-pill")
		if _, err := js.PublishMsg(msg, nats.Context(ctx)); err != nil {
			return err
		}
		fmt.Printf("INJECTED poison_msg_id=%s subject=%s\n", *injectPoison, outbox.SubjectOrders)
		return nil
	}

	if *inspect {
		info, err := js.StreamInfo(outbox.StreamDLQ)
		if err != nil {
			return err
		}
		fmt.Printf("DLQ stream=%s messages=%d\n", outbox.StreamDLQ, info.State.Msgs)
		for seq := info.State.FirstSeq; seq <= info.State.LastSeq && info.State.Msgs > 0; seq++ {
			rawMsg, getErr := js.GetMsg(outbox.StreamDLQ, seq)
			if getErr != nil {
				continue
			}
			fmt.Printf("seq=%d orig_msg_id=%s reason=%q\n",
				seq,
				rawMsg.Header.Get(outbox.HeaderOriginalMsgID),
				rawMsg.Header.Get(outbox.HeaderFailureReason),
			)
		}
		return nil
	}

	if *msgID == "" || *fixPayload == "" {
		return fmt.Errorf("specify --inspect, --inject-poison-id, or both --msg-id and --fix-payload")
	}

	jsonBytes, err := os.ReadFile(*fixPayload)
	if err != nil {
		return err
	}
	var repaired RepairedOrderJSON
	if err := json.Unmarshal(jsonBytes, &repaired); err != nil {
		return fmt.Errorf("parse fix-payload json: %w", err)
	}
	if repaired.EventID == "" {
		repaired.EventID = *msgID + "-repaired"
	}

	evBytes, err := proto.Marshal(&depotgridv1.OrderCompletedEvent{
		EventId:          repaired.EventID,
		OrderId:          repaired.OrderID,
		AccountId:        repaired.AccountID,
		GameIds:          repaired.GameIDs,
		CurrencyCode:     repaired.CurrencyCode,
		TotalCents:       repaired.TotalCents,
		OccurredAtUnixMs: time.Now().UTC().UnixMilli(),
	})
	if err != nil {
		return err
	}

	pubMsg := nats.NewMsg(outbox.SubjectOrders)
	pubMsg.Header.Set(nats.MsgIdHdr, repaired.EventID)
	pubMsg.Data = evBytes
	if _, err := js.PublishMsg(pubMsg, nats.Context(ctx)); err != nil {
		return err
	}

	// Purge matching message sequence(s) from COMMERCE_DLQ once replayed.
	if info, sErr := js.StreamInfo(outbox.StreamDLQ); sErr == nil && info.State.Msgs > 0 {
		for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
			rawMsg, getErr := js.GetMsg(outbox.StreamDLQ, seq)
			if getErr == nil && rawMsg.Header.Get(outbox.HeaderOriginalMsgID) == *msgID {
				_ = js.DeleteMsg(outbox.StreamDLQ, seq)
			}
		}
	}
	fmt.Printf("REPLAYED orig_msg_id=%s repaired_event_id=%s order_id=%s\n", *msgID, repaired.EventID, repaired.OrderID)
	return nil
}
