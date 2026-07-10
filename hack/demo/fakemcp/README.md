# banking-mcp

A read-only MCP server exposing banking data (users, accounts, transactions) from local JSON files, built with the [official MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk).

This is a real, spec-compliant MCP server — it works with Claude Desktop, ChatGPT, MCP Inspector, or any other MCP client, over either the stdio or Streamable HTTP transport.

> This package is its own Go module (see `go.mod`), separate from the rest of this repository, so its dependency on the MCP SDK doesn't leak into the main Sentinel module. A `go.work` at the repo root ties the two together for local builds.

## Project structure

```text
fakemcp/
├── cmd/server/main.go          entrypoint: config, wiring, graceful shutdown
├── internal/
│   ├── server/mcp.go           builds the *mcp.Server, registers every tool
│   ├── tools/                  one file per MCP tool: schema + handler
│   ├── service/                validation + orchestration
│   ├── repository/             in-memory, indexed data access
│   ├── models/                 User, Transaction, Account, TransactionSummary
│   ├── validator/               shared validation rules
│   └── config/                  env config + JSON dataset loader
├── go.mod
└── README.md
```

Data flow: **tool handler → service (validates + parses) → repository (pure data access) → back up**. No tool ever touches a repository directly.

## Data

Reads `users.json` and `transactions.json` from `DATA_DIRECTORY` (default: `testdata`, relative to the process's working directory) — this repo's shared sample dataset lives at `../../../testdata` relative to this file, with 1,000 users and 20,000 transactions. Both files are loaded once at startup and cached in memory; nothing is re-read per request.

## Tools

| Tool | Description |
|---|---|
| `search_user` | Search users by any combination of `userId`, `customerId`, `firstName`, `lastName`, `email`, `phone`, `city`. All optional. |
| `get_user` | Get one user by exact `userId`. |
| `get_account_details` | Get account number/type/balance for the account owned by `userId`. |
| `get_balance` | Get the current balance for an exact `accountNumber`. |
| `list_transactions` | List a user's transactions, newest-first by default. Supports `limit`, `offset`, `sortOrder`. |
| `search_transactions` | Search transactions by any combination of `userId`, `accountNumber`, `transactionType`, `channel`, `status`, `minAmount`/`maxAmount`, `fromDate`/`toDate`. All optional, AND-ed together. |
| `get_transaction` | Get one transaction by exact `transactionId`. |
| `get_transaction_summary` | Aggregate totals/counts/highs/averages for a user's debits and credits, optionally bounded by `fromDate`/`toDate`. |
| `health` | Server status and loaded record counts. |

## Configuration

Read from environment variables, all optional:

| Variable | Default | Meaning |
|---|---|---|
| `MCP_TRANSPORT` | `stdio` | `stdio` or `http` |
| `PORT` | `8090` | Listen address for the `http` transport (`:8090`, `127.0.0.1:8090`, etc.) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `DATA_DIRECTORY` | `testdata` | Directory containing `users.json` and `transactions.json` |

## Build

```bash
cd hack/demo/fakemcp
go build -o banking-mcp ./cmd/server
```

## Run — stdio transport

This is what Claude Desktop, ChatGPT's desktop app, and most local MCP clients expect: they launch the binary themselves and speak MCP over its stdin/stdout.

```bash
DATA_DIRECTORY=../../../testdata ./banking-mcp
# or, from the repo root:
DATA_DIRECTORY=testdata ./hack/demo/fakemcp/banking-mcp
```

## Run — Streamable HTTP transport

```bash
MCP_TRANSPORT=http PORT=:8090 DATA_DIRECTORY=testdata ./banking-mcp
```

The server is now reachable at `http://127.0.0.1:8090` for any Streamable-HTTP MCP client (per the [MCP spec](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports)).

## MCP Inspector

[MCP Inspector](https://github.com/modelcontextprotocol/inspector) is the standard way to poke at a server interactively without wiring up a full client.

**Against stdio:**

```bash
npx @modelcontextprotocol/inspector \
  --env DATA_DIRECTORY=/absolute/path/to/testdata \
  /absolute/path/to/banking-mcp
```

**Against Streamable HTTP** (start the server with `MCP_TRANSPORT=http` first, then):

```bash
npx @modelcontextprotocol/inspector http://127.0.0.1:8090
```

Inspector opens a browser UI where you can list tools, inspect their schemas, and call them with real arguments.

## Claude Desktop

Add to `claude_desktop_config.json` (macOS: `~/Library/Application Support/Claude/claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "banking-mcp": {
      "command": "/absolute/path/to/banking-mcp",
      "env": {
        "DATA_DIRECTORY": "/absolute/path/to/testdata"
      }
    }
  }
}
```

Restart Claude Desktop; the tools above become available in any conversation.

## ChatGPT (MCP connector)

In ChatGPT's connector settings, add a custom MCP connector pointed at the Streamable HTTP transport (ChatGPT's connectors require a network-reachable server, not a locally-launched subprocess):

1. Start the server with `MCP_TRANSPORT=http PORT=:8090 ...` on a host ChatGPT can reach.
2. In ChatGPT → Settings → Connectors → Add custom connector, set the URL to `https://your-host:8090`.
3. Approve the tool list when prompted.

(For local testing, tunnel it first, e.g. `ngrok http 8090`.)

## Example requests and responses

**`search_transactions`** — request:

```json
{
  "name": "search_transactions",
  "arguments": {
    "userId": "USR000001",
    "transactionType": "DEBIT",
    "minAmount": 1000,
    "limit": 2
  }
}
```

Response (`structuredContent`):

```json
{
  "transactions": [
    {
      "transactionId": "TXN00000104",
      "userId": "USR000001",
      "accountNumber": "403832645883",
      "timestamp": "2026-05-19T03:16:00Z",
      "transactionType": "DEBIT",
      "channel": "NEFT",
      "amount": 11805.85,
      "balanceAfter": 104384.16,
      "status": "SUCCESS"
    }
  ],
  "total": 10,
  "limit": 2,
  "offset": 0
}
```

**`get_transaction_summary`** — request:

```json
{ "name": "get_transaction_summary", "arguments": { "userId": "USR000001" } }
```

Response:

```json
{
  "totalDebit": 120320.46,
  "totalCredit": 83973.32,
  "debitCount": 11,
  "creditCount": 9,
  "highestDebit": 16864.9,
  "highestCredit": 16110.66,
  "averageDebit": 10938.22,
  "averageCredit": 9330.37
}
```

**Invalid input** — a bad enum value is rejected with a descriptive tool error rather than silently ignored or a generic failure:

```json
{ "name": "search_transactions", "arguments": { "status": "NOT_A_REAL_STATUS" } }
```

```text
validation failed: status "NOT_A_REAL_STATUS" is invalid: must be one of SUCCESS, FAILED, PENDING
```

## Relationship to the rest of this repo

This package replaces what used to live directly at `hack/demo/fakemcp/main.go`: a minimal, bare JSON-RPC-over-HTTP stand-in used only by `make demo-up` to exercise Sentinel's own `internal/mcp` client. That client is intentionally minimal — it skips the MCP `initialize` handshake and expects a plain JSON response body, not the SSE-framed Streamable HTTP responses the real spec (and this server) use.

This server is spec-compliant instead, so it works with real MCP clients (Claude Desktop, ChatGPT, MCP Inspector) — but as a result, Sentinel's own `internal/mcp` client cannot talk to it as-is. `make demo-build` still compiles this binary, but wiring it back into `make demo-up` as a live Sentinel `DataSource` would require updating `internal/mcp`'s client to perform a real MCP handshake, which is a separate piece of work.
