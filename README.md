# discord-daily-quiz-bot

毎日 JST 12:00 にリセットされ、対象ユーザーに「常識問題 3問＋国語・算数/数学 5問（計8問）」の 4択テストを課し、合格するまで `#認証チャンネル` 以外の閲覧を制限する Discord Bot（Go + Cloud Run + Cloud Scheduler + Firestore）。

現行の `discord-post-notifier` と同じ GCP プロジェクト（`YOUR_PROJECT_ID` / `asia-northeast1`）に同居し、無料枠（実質 $0/月）で運用できる設計になっている。

## 問題バンク（計 320 問）

- `questions/common_sense.json`: 120 問（社会常識・マナー・お金/税金/契約・対人配慮）
- `questions/japanese.json`: 100 問（小5〜中3レベルの漢字・ことわざ・慣用句・敬語・四字熟語）
- `questions/math.json`: 100 問（小5〜中3レベルの小数/分数・割合/割引/消費税・速さ・比・一次方程式・図形）

直近出題履歴（常識 90問 / 国数 150問）を回避して出題するため、1ヶ月の重複を最小限に抑える。

## 開発・テスト

```sh
go vet ./...
go test -race -count=1 ./...
```

問題データのバリデーションのみ実行:

```sh
go run ./cmd/seed-questions -dry-run
```

Firestore へ問題データを投入（`gcloud auth application-default login` 済み、またはサービスアカウント権限あり）:

```sh
GOOGLE_CLOUD_PROJECT=YOUR_PROJECT_ID go run ./cmd/seed-questions
```

## GCP デプロイ（`YOUR_PROJECT_ID` 同居手順）

1. Secret Manager に新 Bot 用のシークレットを作成・登録:
   ```sh
   printf '%s' 'YOUR_QUIZ_PUBLIC_KEY' | gcloud secrets create QUIZ_DISCORD_PUBLIC_KEY --project=YOUR_PROJECT_ID --replication-policy=automatic --data-file=-
   printf '%s' 'YOUR_QUIZ_BOT_TOKEN'  | gcloud secrets create QUIZ_DISCORD_BOT_TOKEN  --project=YOUR_PROJECT_ID --replication-policy=automatic --data-file=-
   for S in QUIZ_DISCORD_PUBLIC_KEY QUIZ_DISCORD_BOT_TOKEN; do
     gcloud secrets add-iam-policy-binding "$S" --project=YOUR_PROJECT_ID \
       --member="serviceAccount:discord-bot-runner@YOUR_PROJECT_ID.iam.gserviceaccount.com" --role="roles/secretmanager.secretAccessor"
   done
   ```
2. Cloud Build & Cloud Run デプロイ:
   ```sh
   gcloud builds submit --project=YOUR_PROJECT_ID --region=asia-northeast1 \
     --tag asia-northeast1-docker.pkg.dev/YOUR_PROJECT_ID/discord-bot-repo/quiz-bot:latest .
   gcloud run deploy discord-daily-quiz-bot \
     --project=YOUR_PROJECT_ID \
     --image=asia-northeast1-docker.pkg.dev/YOUR_PROJECT_ID/discord-bot-repo/quiz-bot:latest \
     --region=asia-northeast1 --platform=managed --min-instances=0 --max-instances=2 --memory=256Mi \
     --allow-unauthenticated \
     --service-account=discord-bot-runner@YOUR_PROJECT_ID.iam.gserviceaccount.com \
     --set-env-vars="GOOGLE_CLOUD_PROJECT=YOUR_PROJECT_ID,DISCORD_APPLICATION_ID=YOUR_QUIZ_APP_ID,SCHEDULER_SA_EMAIL=scheduler-runner@YOUR_PROJECT_ID.iam.gserviceaccount.com,CLOUD_RUN_URL=https://placeholder.invalid/cron/tick" \
     --set-secrets="DISCORD_PUBLIC_KEY=QUIZ_DISCORD_PUBLIC_KEY:latest,DISCORD_BOT_TOKEN=QUIZ_DISCORD_BOT_TOKEN:latest"
   ```
3. 確定した URL を反映し、Cloud Scheduler ジョブを作成（既存と合わせて 2/3 ジョブ）:
   ```sh
   QUIZ_URL=$(gcloud run services describe discord-daily-quiz-bot --project=YOUR_PROJECT_ID --region=asia-northeast1 --format='value(status.url)')
   gcloud run services update discord-daily-quiz-bot --project=YOUR_PROJECT_ID --region=asia-northeast1 \
     --update-env-vars="CLOUD_RUN_URL=${QUIZ_URL}/cron/tick"
   gcloud scheduler jobs create http daily-quiz-tick-job \
     --project=YOUR_PROJECT_ID --location=asia-northeast1 \
     --schedule="* * * * *" --time-zone="Asia/Tokyo" \
     --uri="${QUIZ_URL}/cron/tick" --http-method=POST \
     --oidc-service-account-email="scheduler-runner@YOUR_PROJECT_ID.iam.gserviceaccount.com" \
     --oidc-token-audience="${QUIZ_URL}/cron/tick"
   ```
4. Firestore へ問題データ投入 & コマンド登録:
   ```sh
   GOOGLE_CLOUD_PROJECT=YOUR_PROJECT_ID go run ./cmd/seed-questions
   DISCORD_APPLICATION_ID=YOUR_QUIZ_APP_ID DISCORD_BOT_TOKEN=YOUR_QUIZ_BOT_TOKEN go run ./cmd/register
   ```

## Discord 側の初期セットアップ

1. Developer Portal でアプリを作成し、`bot` + `applications.commands`（権限: `View Channels`, `Send Messages`, `Embed Links`, `Manage Roles`）で招待。Privileged Intents はすべて OFF で可。
2. General Information → **Interactions Endpoint URL** に `<QUIZ_URL>/interactions` を設定。
3. サーバーで `対象者` ロールと `要認証` ロールを作成し、**Bot のロールを両ロールより上位**に配置。
4. `#認証チャンネル` 以外の全チャンネルで `要認証` の「チャンネルを見る」を **×**、`#認証チャンネル` のみ **✓** に設定。
5. 管理者が `/quiz-admin setup` → `/quiz-admin panel` → `/quiz-admin target-add` を実行。
