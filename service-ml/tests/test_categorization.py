import json
import logging

import pytest
from fastapi.testclient import TestClient
from prometheus_client.parser import text_string_to_metric_families

from app import main
from app.main import JsonFormatter, app
from app.model import select_category

client = TestClient(app)

CONFIDENCE_KEYS = {
    "category",
    "subcategory",
    "category_confidence",
    "subcategory_confidence",
}


def assert_categorize_shape(data: dict) -> None:
    assert set(data) <= CONFIDENCE_KEYS
    assert "category" in data
    assert isinstance(data["category_confidence"], (int, float))
    assert 0.0 <= data["category_confidence"] <= 1.0
    if "subcategory" in data:
        assert isinstance(data["subcategory_confidence"], (int, float))
        assert 0.0 <= data["subcategory_confidence"] <= 1.0
    else:
        assert "subcategory_confidence" not in data


def test_healthz():
    response = client.get("api/healthz")
    assert response.status_code == 200
    assert response.json() == {"status": "ok"}


def _metric_samples() -> dict:
    body = client.get("/metrics").text
    return {
        (sample.name, tuple(sorted(sample.labels.items()))): sample.value
        for family in text_string_to_metric_families(body)
        for sample in family.samples
    }


OK_KEY = ("ml_categorize_requests_total", (("status", "ok"),))
ERROR_KEY = ("ml_categorize_requests_total", (("status", "error"),))
DURATION_COUNT_KEY = ("ml_categorize_duration_seconds_count", ())


def test_metrics_count_successful_categorize():
    before = _metric_samples()
    response = client.post(
        "/api/ml/categorize",
        json={"title": "Printer is out of paper", "description": "Paper jam"},
    )
    assert response.status_code == 200
    after = _metric_samples()
    assert after[OK_KEY] == before.get(OK_KEY, 0.0) + 1
    assert after[DURATION_COUNT_KEY] == before.get(DURATION_COUNT_KEY, 0.0) + 1


def test_categorize_error_returns_500_and_counts_error(monkeypatch):
    def boom(text):
        raise RuntimeError("model exploded")

    monkeypatch.setattr(main.classifier, "predict", boom)
    before = _metric_samples().get(ERROR_KEY, 0.0)
    response = TestClient(app, raise_server_exceptions=False).post(
        "/api/ml/categorize",
        json={"title": "Printer is out of paper", "description": "Paper jam"},
    )
    assert response.status_code == 500
    assert _metric_samples()[ERROR_KEY] == before + 1


def test_description_drives_category_when_title_is_neutral():
    response = client.post(
        "/api/ml/categorize",
        json={
            "title": "Help needed",
            "description": "The office wifi keeps dropping and the wireless "
            "signal is weak",
        },
    )
    assert response.status_code == 200
    assert response.json()["category"] == "Network"


def test_json_formatter_emits_parseable_line_with_extra():
    record = logging.LogRecord(
        "remedylog.test", logging.INFO, __file__, 1, "Categorized %s", ("x",), None
    )
    record.duration_s = 0.01
    data = json.loads(JsonFormatter().format(record))
    assert data["message"] == "Categorized x"
    assert data["level"] == "INFO"
    assert data["logger"] == "remedylog.test"
    assert data["duration_s"] == 0.01
    assert "timestamp" in data
    assert "args" not in data and "msg" not in data


def test_categorize_network_wifi():
    payload = {
        "title": "Cannot connect to the main office wifi network",
        "description": "Wifi signal is extremely weak and keeps disconnecting",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Network"
    assert data["subcategory"] == "Wifi"
    assert_categorize_shape(data)


def test_categorize_hardware_printer():
    payload = {
        "title": "Printer is out of paper",
        "description": "Paper jam in the main office printer",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Hardware"
    assert data["subcategory"] == "Printer"
    assert_categorize_shape(data)


def test_categorize_software_word():
    payload = {
        "title": "Microsoft Word keeps crashing",
        "description": "Word document is corrupted and cannot be opened",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Software"
    assert data["subcategory"] == "Word"
    assert_categorize_shape(data)


def test_categorize_unknown_fallback():
    payload = {
        "title": "Requesting financial audit report for Q3",
        "description": "Please provide the latest financial statements "
        "and budget forecasts for the next quarter.",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Other"
    assert "subcategory" not in data
    assert_categorize_shape(data)


@pytest.mark.parametrize(
    "payload",
    [
        {},
        {"title": "Test Title"},
        {"title": "", "description": "Valid description"},
        {"title": "Valid title", "description": ""},
        {"title": "x" * 256, "description": "Valid description"},
        {"title": "Valid title", "description": "x" * 4001},
    ],
    ids=[
        "empty",
        "missing-description",
        "empty-title",
        "empty-description",
        "title-too-long",
        "description-too-long",
    ],
)
def test_categorize_rejects_invalid_payload(payload):
    response = client.post("/api/ml/categorize", json=payload)
    assert response.status_code == 422


def test_select_category_subcategory_belongs_to_best_cat():
    classes = ["Network:Wifi", "Network:LAN", "Hardware:Printer"]
    probs = [0.22, 0.28, 0.40]
    result = select_category(classes, probs)
    assert result == {
        "category": "Network",
        "subcategory": "LAN",
        "category_confidence": 0.5,
        "subcategory_confidence": 0.28,
    }
