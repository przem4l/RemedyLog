import os
import pickle
from app.train import train_model


def test_train_model():
    train_model()
    current_dir = os.path.dirname(os.path.dirname(__file__))
    model_path = os.path.join(current_dir, "app", "data", "model.pkl")

    assert os.path.exists(model_path)
    assert os.path.getsize(model_path) > 0

    with open(model_path, "rb") as f:
        model = pickle.load(f)

    assert hasattr(model, "predict")
    prediction = model.predict(["Cannot connect to the office wifi network"])[0]
    assert isinstance(prediction, str)
    assert "Network" in prediction
