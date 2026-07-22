import os
from typing import Optional
from fastapi import FastAPI
from pydantic import BaseModel, Field
from .model import classifier

from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.instrumentation.fastapi import FastAPIInstrumentor
from opentelemetry.sdk.resources import Resource
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor

app = FastAPI(
    title="RemedyLog ML Service",
    description="Machine Learning service for ticket classification",
    version="1.0.0",
)

endpoint = os.getenv("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317")
insecure = os.getenv("OTEL_EXPORTER_OTLP_INSECURE", "true").lower() == "true"

resource = Resource.create({"service.name": "remedylog-ml"})
provider = TracerProvider(resource=resource)
processor = BatchSpanProcessor(OTLPSpanExporter(endpoint=endpoint, insecure=insecure))
provider.add_span_processor(processor)
trace.set_tracer_provider(provider)

FastAPIInstrumentor.instrument_app(app)


class TicketRequest(BaseModel):
    title: str = Field(min_length=1)
    description: str = Field(min_length=1)


class TicketResponse(BaseModel):
    category: str
    subcategory: Optional[str] = None


class HealthResponse(BaseModel):
    status: str


@app.get("/api/healthz", response_model=HealthResponse)
def healthz():
    return {"status": "ok"}


@app.post(
    "/api/ml/categorize",
    response_model=TicketResponse,
    response_model_exclude_none=True,
)
def categorize_ticket(ticket: TicketRequest):
    full_text = f"{ticket.title}. {ticket.description}"
    prediction = classifier.predict(full_text)

    return prediction
