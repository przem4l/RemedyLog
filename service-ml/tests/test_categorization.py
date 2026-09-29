from fastapi.testclient import TestClient
from app.main import app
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


def test_metrics():
    response = client.get("/metrics")
    assert response.status_code == 200
    body = response.text
    assert "# HELP" in body or "python_info" in body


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


def test_categorize_empty_payload_validation():
    response = client.post("/api/ml/categorize", json={})
    assert response.status_code == 422


def test_categorize_missing_description_validation():
    payload = {"title": "Test Title"}
    response = client.post("/api/ml/categorize", json=payload)
    assert response.status_code == 422


def test_categorize_empty_title_validation():
    payload = {"title": "", "description": "Valid description"}
    response = client.post("/api/ml/categorize", json=payload)
    assert response.status_code == 422


def test_categorize_title_too_long():
    payload = {"title": "x" * 256, "description": "Valid description"}
    response = client.post("/api/ml/categorize", json=payload)
    assert response.status_code == 422


def test_categorize_description_too_long():
    payload = {"title": "Valid title", "description": "x" * 4001}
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


def test_select_category_omits_weak_subcategory():
    classes = ["Network:Wifi", "Network:LAN", "Network:VPN"]
    probs = [0.14, 0.14, 0.14]
    result = select_category(classes, probs)
    assert result == {"category": "Network", "category_confidence": 0.42}
    assert "subcategory" not in result
