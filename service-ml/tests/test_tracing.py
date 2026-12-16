import inspect

from opentelemetry import trace
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export.in_memory_span_exporter import (
    InMemorySpanExporter,
)

from app.main import build_tracer_provider

COMPOSE_ENV = {
    "OTEL_EXPORTER_OTLP_ENDPOINT": "jaeger:4317",
    "OTEL_EXPORTER_OTLP_INSECURE": "true",
}


class RecordingExporter(InMemorySpanExporter):
    def __init__(self, **kwargs):
        super().__init__()
        self.kwargs = kwargs


def test_compose_env_exports_spans_as_remedylog_ml(monkeypatch):
    # The SDK itself reads OTEL_SDK_DISABLED (set by conftest) from os.environ.
    monkeypatch.delenv("OTEL_SDK_DISABLED", raising=False)
    exporters = []

    def make_exporter(**kwargs):
        exporters.append(RecordingExporter(**kwargs))
        return exporters[-1]

    provider = build_tracer_provider(COMPOSE_ENV, exporter_cls=make_exporter)
    assert provider is not None
    provider.get_tracer("test").start_span("probe").end()
    provider.force_flush()
    provider.shutdown()

    [exporter] = exporters
    assert exporter.kwargs == {"endpoint": "jaeger:4317", "insecure": True}
    [span] = exporter.get_finished_spans()
    assert span.resource.attributes["service.name"] == "remedylog-ml"


def test_production_exporter_is_otlp_grpc():
    default = inspect.signature(build_tracer_provider).parameters["exporter_cls"]
    assert default.default is OTLPSpanExporter


def test_sdk_disabled_builds_no_provider():
    env = {**COMPOSE_ENV, "OTEL_SDK_DISABLED": "true"}
    assert build_tracer_provider(env) is None


def test_test_run_installs_no_exporting_provider():
    # conftest sets OTEL_SDK_DISABLED before app.main is imported.
    import app.main  # noqa: F401

    assert not isinstance(trace.get_tracer_provider(), TracerProvider)
