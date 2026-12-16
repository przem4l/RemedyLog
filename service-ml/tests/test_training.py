import os
import tempfile

import joblib
from sklearn.pipeline import Pipeline

from app.train import train_model


def test_train_model():
    with tempfile.TemporaryDirectory() as tmpdir:
        model_path = os.path.join(tmpdir, "model.pkl")
        train_model(model_path)

        assert os.path.exists(model_path)
        assert os.path.getsize(model_path) > 0

        model = joblib.load(model_path)

        assert isinstance(model, Pipeline)
        prediction = model.predict(["Cannot connect to the office wifi network"])[0]
        assert prediction == "Network:Wifi"
