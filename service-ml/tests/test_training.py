import os
import pickle
import tempfile

from app.train import train_model


def test_train_model():
    with tempfile.TemporaryDirectory() as tmpdir:
        model_path = os.path.join(tmpdir, "model.pkl")
        train_model(model_path)

        assert os.path.exists(model_path)
        assert os.path.getsize(model_path) > 0

        with open(model_path, "rb") as f:
            model = pickle.load(f)

        assert hasattr(model, "predict")
        prediction = model.predict(["Cannot connect to the office wifi network"])[0]
        assert isinstance(prediction, str)
        assert "Network" in prediction
