import json
import logging
import os
import time
from typing import Mapping, Optional

from fastapi import FastAPI, Response
from pydantic import BaseModel, Field
from prometheus_client import (
    CONTENT_TYPE_LATEST,
    Counter,
    Histogram,
    generate_latest,
)

from .model import classifier

from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor


class JsonFormatter(logging.Formatter):
    STANDARD_ATTRS = {
        "args",
        "asctime",
        "created",
        "exc_info",
        "exc_text",
        "filename",
        "funcName",
        "levelname",
        "levelno",
        "lineno",
        "module",
        "msecs",
        "msg",
        "message",
        "name",
        "pathname",
        "process",
        "processName",
        "relativeCreated",
        "stack_info",
        "thread",
        "threadName",
        "taskName",
    }

    def format(self, record: logging.LogRecord) -> str:
        log_obj = {
            "timestamp": self.formatTime(record, self.datefmt),
            "level": record.levelname,
            "logger": record.name,
            "message": record.getMessage(),
        }
        if record.exc_info:
            log_obj["exception"] = self.formatException(record.exc_info)
        for key, val in record.__dict__.items():
            if key not in self.STANDARD_ATTRS:
                log_obj[key] = val
        return json.dumps(log_obj)


handler = logging.StreamHandler()
handler.setFormatter(JsonFormatter())
logging.basicConfig(level=logging.INFO, handlers=[handler])

logger = logging.getLogger(__name__)

logger.info("Starting RemedyLog ML Service")

CATEGORIZE_REQUESTS = Counter(
    "ml_categorize_requests_total",
    "Total categorize requests",
    ["status"],
)
CATEGORIZE_DURATION = Histogram(
    "ml_categorize_duration_seconds",
    "Categorize request duration in seconds",
)

app = FastAPI(
    title="RemedyLog ML Service",
    description="Machine Learning service for ticket classification",
    version="1.0.0",
)

SERVICE_NAME = "remedylog-ml"


def build_tracer_provider(
    environ: Mapping[str, str], exporter_cls=OTLPSpanExporter
) -> Optional[TracerProvider]:
    """Return an OTLP-exporting provider, or None when OTEL_SDK_DISABLED=true.

    Tests set OTEL_SDK_DISABLED so importing the app never opens a gRPC
    exporter; Compose and k8s leave it unset and export as before.
    """
    if environ.get("OTEL_SDK_DISABLED", "").strip().lower() == "true":
        return None
    endpoint = environ.get("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317")
    insecure = environ.get("OTEL_EXPORTER_OTLP_INSECURE", "true").lower() == "true"
    provider = TracerProvider(resource=Resource.create({"service.name": SERVICE_NAME}))
    provider.add_span_processor(
        BatchSpanProcessor(exporter_cls(endpoint=endpoint, insecure=insecure))
    )
    return provider


provider = build_tracer_provider(os.environ)
if provider is None:
    logger.info("Tracing disabled by OTEL_SDK_DISABLED")
else:
    trace.set_tracer_provider(provider)

FastAPIInstrumentor.instrument_app(app)


class TicketRequest(BaseModel):
    title: str = Field(min_length=1, max_length=255)
    description: str = Field(min_length=1, max_length=4000)


class TicketResponse(BaseModel):
    category: str
    subcategory: Optional[str] = None
    category_confidence: float = Field(ge=0, le=1)
    subcategory_confidence: Optional[float] = Field(default=None, ge=0, le=1)


class HealthResponse(BaseModel):
    status: str


@app.get("/api/healthz", response_model=HealthResponse)
def healthz():
    return {"status": "ok"}


@app.get("/metrics")
def metrics():
    return Response(generate_latest(), media_type=CONTENT_TYPE_LATEST)


@app.post(
    "/api/ml/categorize",
    response_model=TicketResponse,
    response_model_exclude_none=True,
)
def categorize_ticket(ticket: TicketRequest):
    start_time = time.time()
    try:
        full_text = f"{ticket.title}. {ticket.description}"
        prediction = classifier.predict(full_text)

        duration = time.time() - start_time
        CATEGORIZE_DURATION.observe(duration)
        CATEGORIZE_REQUESTS.labels(status="ok").inc()
        logger.info(
            "Categorized ticket",
            extra={
                "duration_s": round(duration, 4),
                "category": prediction["category"],
            },
        )
        return prediction
    except Exception as e:
        CATEGORIZE_REQUESTS.labels(status="error").inc()
        logger.error(
            "Error during prediction",
            exc_info=True,
            extra={"error": str(e)},
        )
        raise
