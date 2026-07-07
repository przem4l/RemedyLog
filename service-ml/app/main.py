from fastapi import FastAPI
from pydantic import BaseModel
from .model import classifier

app = FastAPI(
    title="RemedyLog ML Service",
    description="Machine Learning service for ticket classification",
    version="1.0.0",
)


from typing import Optional


class TicketRequest(BaseModel):
    title: str
    description: str


class TicketResponse(BaseModel):
    category: str
    subcategory: Optional[str] = None


@app.get("/healthz")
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
