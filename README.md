# Shaadi Seating Solver

Constraint-driven wedding seating planner that uses **real guest data**, per-table physical traits, explicit hard/soft seating rules, and a Go simulated-annealing solver — deployed live on **AWS (`ap-south-1`)**.

Demo data is strictly opt-in; real events start blank and never substitute placeholder guests or hardcoded seating templates.

## Live Deployment

| Endpoint | URL |
| --- | --- |
| **Web App (React SPA + Go API)** | http://35.154.91.43 |
| **Health & Runtime Status** | http://35.154.91.43/api/health |

> **Note:** The EC2 host currently serves plain HTTP on its public IPv4 address (no custom domain/TLS certificate attached yet).

## Architecture

A single hardened ARM64 EC2 instance serves the compiled React frontend (`web/dist`) and the Go standard-library `net/http` API on port `80`, backed by DynamoDB, versioned S3 snapshots, and Amazon Bedrock (`Converse` API) with an honest deterministic fallback.

```mermaid
flowchart LR
    U["User Browser"] -->|"HTTP :80 (REST JSON + SPA)"| EC2["EC2 t4g.small (AL2023 ARM64)<br/>Go net/http + SA Solver + web/dist"]
    EC2 -->|"TransactWriteItems / Query<br/>(META, V#, GSI1, Job TTL)"| DDB["Amazon DynamoDB<br/>PlansTable & JobsTable"]
    EC2 -->|"PutObject / GetObject<br/>(SSE-S3 AES256, IfNoneMatch)"| S3["Amazon S3<br/>Versioned Plan Snapshots"]
    EC2 -->|"Converse API<br/>(apac.amazon.nova-micro-v1:0)"| BR["Amazon Bedrock"]
    BR -.->|"Fallback on API/account hold<br/>(surfaced honestly in UI)"| FB["Deterministic Local<br/>Note Parser"]
    SSM["AWS SSM Session Manager"] -.->|"Admin access (no SSH :22)"| EC2
```

### AWS Infrastructure (`ap-south-1`)

Defined as Infrastructure as Code in [infra/template.yaml](infra/template.yaml) and [infra/ec2-app.yaml](infra/ec2-app.yaml):

- **Compute ([ec2-app.yaml](infra/ec2-app.yaml))**: `t4g.small` (Amazon Linux 2023 ARM64), IMDSv2 required, encrypted `gp3` EBS volume, least-privilege IAM instance profile, `systemd` service (`shaadi.service`) running as non-root user `shaadi` on port `80`, inbound TCP `80` only (**no SSH port 22**; managed via AWS SSM Session Manager).
- **Database ([template.yaml](infra/template.yaml))**: Two `PAY_PER_REQUEST` DynamoDB tables with SSE and Point-in-Time Recovery (`DeletionPolicy: Retain`):
  - `PlansTable`: Single-table keys (`pk=PLAN#<id>`, `sk=META | V#<6-digit>`), optimistic version locking via `TransactWriteItems`, and `GSI1` for listing plans.
  - `JobsTable`: Async solver job tracking with `byPlanId` GSI and TTL expiration (`expiresAt`).
- **Object Storage ([template.yaml](infra/template.yaml))**: Versioned S3 bucket (`SSE-S3 AES256`, `BucketOwnerEnforced`, all four public-access blocks enabled, `aws:SecureTransport: false` deny policy, `DeletionPolicy: Retain`) storing full plan snapshots at `plans/{planId}/v/{000001}.json` so large events (1,500+ guests) never hit DynamoDB's 400 KB item limit. `CreatePlan` uses a metadata pre-check plus conditional `IfNoneMatch: "*"` to prevent duplicate overwrites.
- **Note Interpretation (`internal/notes/bedrock.go`)**: Calls Amazon Bedrock `Converse` (`apac.amazon.nova-micro-v1:0`, `MaxTokens: 512`, `Temperature: 0`, adaptive retry up to 5 attempts) and strictly validates every returned rule against registered guest/table IDs to reject hallucinations. If Bedrock returns an error, it falls back cleanly to the deterministic local parser and surfaces `provider` and `fallbackReason` in the UI.
- **IAM**: Scoped least-privilege managed policy (`AppLeastPrivilegePolicy`) limited strictly to the two tables, the plan bucket prefix, and the Bedrock inference profile / foundation model ARNs.

> **Current Bedrock Status:** On the deployed AWS account, `bedrock-runtime converse` currently returns `ValidationException: Operation not allowed` (account-level Bedrock access restriction). The live app honestly displays `Interpreter: Deterministic Local Parser` along with the fallback reason and works end-to-end with zero disruption. Once account invocation access is enabled, the server automatically switches to `apac.amazon.nova-micro-v1:0` without code changes.

## Key Features & 6-Stage Workflow

| Stage | Capability |
| --- | --- |
| **1. Event Setup** | Create real events (no auto-seeded demo data), manage families/groups (soft preference vs strict together), add/edit/delete guests with age category, wheelchair access, draught avoidance, preferred zone, special assistance, relationships, and free-text notes. Search/filter guests and bulk import via CSV with inline resolution of unmatched/ambiguous names. |
| **2. Table Setup** | Configure every physical table independently: name, seating capacity, wheelchair accessibility, zone (`warm`, `neutral`, `vip`, `near-door`), near-door flag, and draught exposure. |
| **3. Seating Rules** | Visual builder for hard constraints (must sit together, must separate, wheelchair access, table pins) vs soft preferences (family grouping, draught avoidance for seniors, zone preferences). Free-text notes are reviewed explicitly with **Convert to Rule** and **Mark Informational Only** actions — unsupported notes are never faked as applied. |
| **4. Validation** | Pre-solve feasibility gate checking registered guests vs available seats, wheelchair compatibility, invalid references, rule contradictions, and unparsed notes. Blocks impossible solves (`HTTP 422 INFEASIBLE`) with actionable explanations. |
| **5. Generate Seating** | Unlocked only when validation passes. Runs an asynchronous solver job using greedy atomic hard-block construction, simulated annealing, and a polish pass. |
| **6. Seating Results** | Displays real guest names grouped by table, capacity utilization, hard/soft rule audit, explanations, version history, and **Add Last-Minute RSVP** with minimal-disruption re-solving (churn tracking). |

An optional **Load Demo Data** button is kept completely separate for hackathon demonstrations.

## Repository Structure

```text
cmd/server/             Go entrypoint (serves API + built web/dist SPA)
internal/domain/        Models, validation, infeasibility checks, note parser
internal/notes/         Amazon Bedrock Converse API interpreter + fallback
internal/solver/        Hard-block construction, scorer, simulated annealing
internal/store/         Repository interface + memory and DynamoDB/S3 adapters
internal/service/       Plan CRUD, versioning, async job orchestration, metrics
internal/api/           Go stdlib net/http router, handlers, middleware, tests
internal/seed/          Opt-in demo event generator
infra/template.yaml     CloudFormation stack: DynamoDB, S3, IAM policy
infra/ec2-app.yaml      CloudFormation stack: hardened ARM64 EC2 host
web/                    React 19 + TypeScript + Vite 6-stage glassmorphic UI
```

## API Overview

All routes are served by Go standard-library `net/http` (`internal/api/router.go`):

- `GET /api/health` — Service health and runtime config (`storeMode`, `notesProvider`, `awsRegion`, `bedrockModelId`)
- `POST /api/seed` — Create an explicit opt-in demo event
- `POST / GET /api/plans`, `GET / PUT / DELETE /api/plans/{id}` — Event CRUD
- `POST /api/plans/{id}/guests`, `POST /api/plans/{id}/guests/bulk`, `PUT / DELETE /api/plans/{id}/guests/{guestId}` — Guest CRUD & bulk import
- `POST /api/plans/{id}/groups`, `PUT / DELETE /api/plans/{id}/groups/{groupId}` — Family/group management
- `POST /api/plans/{id}/tables`, `PUT / DELETE /api/plans/{id}/tables/{tableId}` — Per-table management
- `POST /api/plans/{id}/constraints`, `PUT / DELETE /api/plans/{id}/constraints/{constraintId}` — Hard/soft rules
- `GET / POST /api/plans/{id}/validate` — Feasibility & contradiction check
- `POST /api/plans/{id}/interpret-notes` — Bedrock Converse / deterministic note review & acknowledgment
- `POST /api/plans/{id}/solve`, `POST /api/plans/{id}/rsvp` — Start async solve or last-minute RSVP re-solve
- `GET /api/jobs/{jobId}` — Poll async solve job status
- `GET /api/plans/{id}/versions`, `GET /api/plans/{id}/versions/{version}`, `GET /api/plans/{id}/metrics` — History & metrics

## Environment Variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `PORT` | `8080` | HTTP listen port (`80` on EC2) |
| `CORS_ORIGIN` | `*` | Allowed CORS origin |
| `WEB_DIST_DIR` | `web/dist` | Directory containing built frontend assets |
| `STORE_MODE` | auto (`aws` if tables+bucket set, else `memory`) | Persistence backend (`aws` or `memory`) |
| `NOTES_PROVIDER` | auto (`bedrock` in `aws` mode, else `deterministic`) | Note interpreter (`bedrock` or `deterministic`) |
| `AWS_REGION` | `ap-south-1` | AWS region for SDK clients |
| `DDB_PLANS_TABLE` | — | DynamoDB plans table name (required for `STORE_MODE=aws`) |
| `DDB_JOBS_TABLE` | — | DynamoDB jobs table name (required for `STORE_MODE=aws`) |
| `S3_PLANS_BUCKET` | — | S3 bucket name for plan snapshots (required for `STORE_MODE=aws`) |
| `BEDROCK_MODEL_ID` | `apac.amazon.nova-micro-v1:0` | Bedrock inference profile ID |

## Local Development

**Prerequisites:** Go `1.25+`, Node.js `20+`, npm.

Run the Go backend (defaults to in-memory storage + deterministic note parser when AWS env vars are unset):

```powershell
go run ./cmd/server
```

Run the React frontend dev server (in a second terminal):

```powershell
cd web
npm install
npm run dev
```

To build and serve everything from a single Go binary:

```powershell
cd web
npm run build
cd ..
go build -o shaadi-server ./cmd/server
./shaadi-server
```

## Testing

```powershell
# Backend
go vet ./...
go test -v ./...

# Frontend
cd web
npm test
npm run build
```

Backend tests cover the 10 real-guest workflow scenarios (wheelchair access, must-separate, must-sit-together, senior draught preference, family grouping, insufficient capacity infeasibility, edit & re-solve, minimal-disruption RSVP, no demo fallback, and 1,500-guest HTTP solve), DynamoDB/S3 optimistic locking & duplicate safety, and Bedrock `Converse` validation/fallback behavior. Frontend tests cover CSV unresolved/ambiguous reference mapping and end-to-end guest/table/rule workflows.

## AWS Deployment (CloudFormation)

1. Deploy the backend data & IAM stack ([infra/template.yaml](infra/template.yaml)) in `ap-south-1`:
   ```bash
   aws cloudformation deploy \
     --stack-name shaadi-seating-solver \
     --template-file infra/template.yaml \
     --region ap-south-1 \
     --capabilities CAPABILITY_IAM
   ```
2. Cross-compile the Go binary for `linux/arm64`, build `web/dist`, archive both as `shaadi-app.tar.gz`, and upload to `s3://<PlansBucketName>/releases/shaadi-app.tar.gz`.
3. Deploy the hardened EC2 host stack ([infra/ec2-app.yaml](infra/ec2-app.yaml)) passing `VpcId`, `SubnetId`, and the outputs from step 1 (`PlansTableName`, `JobsTableName`, `PlansBucketName`, `AppLeastPrivilegePolicyArn`).
4. Verify `http://<PublicIP>/api/health` returns `"status": "ok"` and `"storeMode": "aws"`.

## Security & Cleanup Notes

- No credentials or secrets are committed to this repository; the EC2 host authenticates exclusively via IMDSv2 and its least-privilege IAM role.
- `PlansTable`, `JobsTable`, and `PlansBucket` carry `DeletionPolicy: Retain` — delete them manually after tearing down the CloudFormation stacks if you want zero retained resources.
- Attach an ALB + ACM certificate (or reverse proxy with TLS) if deploying with a custom domain over HTTPS.
