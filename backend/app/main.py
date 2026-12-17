"""FastAPI application entrypoint for WarmRoute."""

from fastapi import FastAPI
from pydantic import BaseModel


class HealthResponse(BaseModel):
    """Health check response schema."""

    status: str
    service: str


app = FastAPI(
    title="WarmRoute API",
    description="Multi-factor, safety-aware pedestrian navigation recommendations for Madhapur, Hyderabad.",
    version="0.1.0",
)


@app.get("/health", response_model=HealthResponse, tags=["system"])
def health_check() -> HealthResponse:
    """Return service liveness status."""
    return HealthResponse(status="ok", service="warmroute-backend")
