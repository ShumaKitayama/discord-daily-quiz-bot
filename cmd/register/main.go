// Command register registers the /quiz-admin slash command with Discord.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

type option struct {
	Type         int      `json:"type"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Required     bool     `json:"required,omitempty"`
	Choices      []choice `json:"choices,omitempty"`
	ChannelTypes []int    `json:"channel_types,omitempty"`
	MinValue     *int     `json:"min_value,omitempty"`
	MaxValue     *int     `json:"max_value,omitempty"`
	Options      []option `json:"options,omitempty"`
}

type choice struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type command struct {
	Name                     string   `json:"name"`
	Type                     int      `json:"type"`
	Description              string   `json:"description"`
	DefaultMemberPermissions string   `json:"default_member_permissions"`
	Contexts                 []int    `json:"contexts"`
	Options                  []option `json:"options"`
}

const (
	typeSubCommand = 1
	typeString     = 3
	typeInteger    = 4
	typeUser       = 6
	typeChannel    = 7
	typeRole       = 8
)

func ptr(i int) *int { return &i }

func definition() command {
	return command{
		Name:                     "quiz-admin",
		Type:                     1,
		Description:              "毎日テスト認証Botの設定・対象者管理を行います（管理者用）",
		DefaultMemberPermissions: "32", // MANAGE_GUILD
		Contexts:                 []int{0},
		Options: []option{
			{Type: typeSubCommand, Name: "setup", Description: "対象者ロール・要認証ロール・認証チャンネルを設定します", Options: []option{
				{Type: typeRole, Name: "target_role", Description: "対象者ロール（恒久付与）", Required: true},
				{Type: typeRole, Name: "unverified_role", Description: "要認証ロール（制限用）", Required: true},
				{Type: typeChannel, Name: "auth_channel", Description: "認証テストを行うチャンネル", Required: true, ChannelTypes: []int{0}},
				{Type: typeInteger, Name: "cooldown_sec", Description: "誤答時の待機秒数（デフォルト15秒、0〜300）", MinValue: ptr(0), MaxValue: ptr(300)},
			}},
			{Type: typeSubCommand, Name: "panel", Description: "認証チャンネルにテスト開始ボタンパネルを設置します"},
			{Type: typeSubCommand, Name: "target-add", Description: "テスト対象者を追加し、ロールを付与します", Options: []option{
				{Type: typeUser, Name: "user", Description: "対象ユーザー", Required: true},
			}},
			{Type: typeSubCommand, Name: "target-remove", Description: "テスト対象者から除外し、ロールを外します", Options: []option{
				{Type: typeUser, Name: "user", Description: "対象ユーザー", Required: true},
			}},
			{Type: typeSubCommand, Name: "force-unlock", Description: "指定ユーザーの本日の制限を強制解除します", Options: []option{
				{Type: typeUser, Name: "user", Description: "対象ユーザー", Required: true},
			}},
			{Type: typeSubCommand, Name: "force-lock", Description: "指定ユーザーを強制的に再認証状態にします", Options: []option{
				{Type: typeUser, Name: "user", Description: "対象ユーザー", Required: true},
			}},
			{Type: typeSubCommand, Name: "status", Description: "対象者の本日のクリア状況を確認します", Options: []option{
				{Type: typeUser, Name: "user", Description: "特定ユーザーのみ確認する場合に指定"},
			}},
			{Type: typeSubCommand, Name: "question-add", Description: "4択問題を1問追加・更新します", Options: []option{
				{Type: typeString, Name: "id", Description: "問題ID（例: cm_121）", Required: true},
				{Type: typeString, Name: "category", Description: "カテゴリ", Required: true, Choices: []choice{
					{Name: "常識問題", Value: "common"},
					{Name: "国語", Value: "japanese"},
					{Name: "算数・数学", Value: "math"},
				}},
				{Type: typeString, Name: "prompt", Description: "問題文", Required: true},
				{Type: typeString, Name: "choice1", Description: "選択肢1", Required: true},
				{Type: typeString, Name: "choice2", Description: "選択肢2", Required: true},
				{Type: typeString, Name: "choice3", Description: "選択肢3", Required: true},
				{Type: typeString, Name: "choice4", Description: "選択肢4", Required: true},
				{Type: typeInteger, Name: "answer", Description: "正解番号（1〜4）", Required: true, MinValue: ptr(1), MaxValue: ptr(4)},
				{Type: typeString, Name: "explanation", Description: "解説文", Required: true},
			}},
			{Type: typeSubCommand, Name: "question-disable", Description: "指定した問題IDを出題から無効化します", Options: []option{
				{Type: typeString, Name: "id", Description: "問題ID", Required: true},
			}},
		},
	}
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	printOnly := flag.Bool("print", false, "print JSON payload and exit")
	flag.Parse()

	body, err := json.Marshal([]command{definition()})
	if err != nil {
		return err
	}
	if *printOnly {
		fmt.Println(string(body))
		return nil
	}

	appID, token, guildID := os.Getenv("DISCORD_APPLICATION_ID"), os.Getenv("DISCORD_BOT_TOKEN"), os.Getenv("DISCORD_GUILD_ID")
	if appID == "" || token == "" {
		return fmt.Errorf("DISCORD_APPLICATION_ID and DISCORD_BOT_TOKEN are required")
	}
	url := fmt.Sprintf("https://discord.com/api/v10/applications/%s/commands", appID)
	scope := "global"
	if guildID != "" {
		url = fmt.Sprintf("https://discord.com/api/v10/applications/%s/guilds/%s/commands", appID, guildID)
		scope = "guild " + guildID
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bot "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("discord returned %d: %s", resp.StatusCode, out)
	}
	fmt.Printf("registered /quiz-admin (%s)\n", scope)
	return nil
}
