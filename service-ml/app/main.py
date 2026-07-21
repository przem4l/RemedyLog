from fastapi import FastAPI
from pydantic import BaseModel, Field
from .model import classifier
from typing import Optional

app = FastAPI(
    title="RemedyLog ML Service",
    description="Machine Learning service for ticket classification",
    version="1.0.0",
)


class TicketRequest(BaseModel):
    title: str = Field(min_length=1)
    description: str = Field(min_length=1)


class TicketResponse(BaseModel):
    category: str
    subcategory: Optional[str] = None


class HealthResponse(BaseModel):
    status: str


@app.get("/api/healthz", response_model=HealthResponse)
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
