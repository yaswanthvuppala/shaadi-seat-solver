"""FastAPI application entrypoint for WarmRoute."""

from __future__ import annotations

import os
from contextlib import asynccontextmanager
from typing import AsyncIterator

from fastapi import FastAPI
from fastapi.middleware.cors import CORSMiddleware
from pydantic import BaseModel

from backend.app.api.routes import router as v1_router
from backend.app.graph import load_graph


class HealthResponse(BaseModel):
    """Health check response schema."""

    status: str
    service: str


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncIterator[None]:
    """Load the pedestrian graph into app.state once at startup."""
    if getattr(app.state, "graph", None) is None:
        app.state.graph = load_graph()
    yield


def _parse_cors_origins() -> list[str]:
    raw = os.getenv("CORS_ORIGINS", "*").strip()
    if not raw or raw == "*":
        return ["*"]
    return [origin.strip() for origin in raw.split(",") if origin.strip()]


app = FastAPI(
    title="WarmRoute API",
    description="Multi-factor, safety-aware pedestrian navigation recommendations for Madhapur, Hyderabad.",
    version="0.2.0",
    lifespan=lifespan,
)

app.add_middleware(
    CORSMiddleware,
    allow_origins=_parse_cors_origins(),
    allow_credentials=False,
    allow_methods=["*"],
    allow_headers=["*"],
)

app.include_router(v1_router)


@app.get("/health", response_model=HealthResponse, tags=["system"])
def health_check() -> HealthResponse:
    """Return service liveness status."""
    return HealthResponse(status="ok", service="warmroute-backend")
