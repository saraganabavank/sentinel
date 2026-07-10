"""GLiNER PII detection sidecar for Sentinel.

Wraps urchade/gliner_large-v2.1 (Apache 2.0) behind a gRPC service (see
pkg/proto/pii/v1/pii.proto) so internal/pii.GLiNERClient (a Go grpc-go
client — GLiNER has no Go SDK) can call it. This is Layer 2 of Sentinel's
PII detection: contextual entities (a person's name, a free-text address)
that no regex can express. Layer 1 (regex + Luhn, internal/pii) always runs
regardless of whether this service is up.

Run with:
    pip install -r requirements.txt
    python app.py

Regenerate pii_pb2.py / pii_pb2_grpc.py after editing the .proto with:
    python -m grpc_tools.protoc -I ../../pkg/proto/pii/v1 \\
        --python_out=. --grpc_python_out=. \\
        ../../pkg/proto/pii/v1/pii.proto
"""

from concurrent import futures

import grpc
from gliner import GLiNER

import pii_pb2
import pii_pb2_grpc

ADDRESS = "127.0.0.1:9210"

model = GLiNER.from_pretrained("urchade/gliner_large-v2.1")


class PIIDetectorServicer(pii_pb2_grpc.PIIDetectorServicer):
    def Detect(self, request, context):
        if not request.text or not request.labels:
            return pii_pb2.DetectResponse()
        predictions = model.predict_entities(request.text, list(request.labels))
        entities = [
            pii_pb2.Entity(
                text=p["text"],
                label=p["label"],
                score=float(p["score"]),
                start=int(p["start"]),
                end=int(p["end"]),
            )
            for p in predictions
        ]
        return pii_pb2.DetectResponse(entities=entities)


def serve() -> None:
    server = grpc.server(futures.ThreadPoolExecutor(max_workers=10))
    pii_pb2_grpc.add_PIIDetectorServicer_to_server(PIIDetectorServicer(), server)
    server.add_insecure_port(ADDRESS)
    server.start()
    print(f"gliner grpc service listening on {ADDRESS}")
    server.wait_for_termination()


if __name__ == "__main__":
    serve()
