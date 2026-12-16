import os

# Must run before app.main is imported: it builds the OTLP exporter at import
# time. Without this, every run tries to ship spans to localhost:4317 and, with
# no collector, stalls ~10 s at exit on the export deadline.
os.environ["OTEL_SDK_DISABLED"] = "true"


def pytest_configure(config):
    # joblib.load on NumPy >= 2.5; narrow to this message and module only.
    config.addinivalue_line(
        "filterwarnings",
        "ignore:Setting the shape on a NumPy array has been deprecated"
        ":DeprecationWarning:joblib.numpy_pickle",
    )
