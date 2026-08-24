import logging
import os
from typing import Optional

import joblib

try:
    from app.model import build_and_train_model
except ImportError:
    from model import build_and_train_model


def train_model(model_path: Optional[str] = None):
    if model_path is None:
        current_dir = os.path.dirname(__file__)
        model_path = os.path.join(current_dir, "data", "model.pkl")

    model = build_and_train_model()
    joblib.dump(model, model_path)

    logging.getLogger(__name__).info(
        "Saved trained model to disk",
        extra={"path": model_path},
    )


if __name__ == "__main__":
    train_model()
