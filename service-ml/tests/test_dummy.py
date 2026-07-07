from fastapi.testclient import TestClient
from app.main import app

client = TestClient(app)


def test_healthz():
    response = client.get("/healthz")
    assert response.status_code == 200
    assert response.json() == {"status": "ok"}


def test_categorize_ticket():
    payload = {
        "title": "WiFi is not working on the 3rd floor",
        "description": "Wifi is completely down, router flashes red",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert "category" in data
    assert data["category"] == "Network"