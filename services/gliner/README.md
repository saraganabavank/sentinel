# GLiNER PII detection sidecar

Wraps [urchade/gliner_large-v2.1](https://huggingface.co/urchade/gliner_large-v2.1)
(Apache 2.0) behind a gRPC service (`pkg/proto/pii/v1/pii.proto`). This is
Layer 2 of Sentinel's PII detection — contextual entities (a person's name,
a free-text address) that no regex can express. See
`internal/pii/mlclient.go` for the Go side of this contract, and
`internal/pii/pii.go`'s `RuleML` for how a `PIIPolicy` resource declares
which labels to ask for.

Not a Go library: GLiNER is PyTorch-based with no Go SDK, so this runs as a
separate process that `sentinel-server` calls over gRPC.

## Run it

```bash
cd services/gliner
python3 -m venv .venv && source .venv/bin/activate
pip install -r requirements.txt
python app.py
```

First run downloads the `gliner_large-v2.1` weights (~1.5GB) from Hugging
Face — expect it to take a while and to need real CPU/RAM (a GPU is not
required but speeds up inference). Listens on `127.0.0.1:9210` by default
(see `ADDRESS` in `app.py`).

## Point sentinel-server at it

```bash
bin/sentinel-server --pii.gliner-endpoint=127.0.0.1:9210
```

Or set it in the config file / `SENTINEL_PII_GLINER_ENDPOINT` env var. It's
a plain gRPC target (`host:port`, no scheme). Leaving it unset disables this
layer entirely — Layer 1 (regex/Luhn) is unaffected, and any `PIIPolicy`
rule with `type: ml` simply never fires.

## Regenerating the stubs

If `pkg/proto/pii/v1/pii.proto` changes, regenerate both sides:

```bash
# Go (from repo root)
protoc --go_out=. --go_opt=paths=source_relative \
       --go-grpc_out=. --go-grpc_opt=paths=source_relative \
       pkg/proto/pii/v1/pii.proto

# Python (from services/gliner/)
python -m grpc_tools.protoc -I ../../pkg/proto/pii/v1 \
    --python_out=. --grpc_python_out=. \
    ../../pkg/proto/pii/v1/pii.proto
```

## API

`PIIDetector.Detect(DetectRequest{text, labels}) -> DetectResponse{entities}`
— see the `.proto` for exact field definitions.
