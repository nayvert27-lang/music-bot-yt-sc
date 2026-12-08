import asyncio
import logging
import os
from contextlib import asynccontextmanager

import httpx
from fastapi import FastAPI, File, HTTPException, UploadFile
from pydantic import BaseModel

from . import recognize as rec
from . import yandex

logging.basicConfig(level=os.getenv("LOG_LEVEL", "INFO").upper())
log = logging.getLogger("media-worker")

MAX_UPLOAD = int(os.getenv("MAX_UPLOAD_BYTES", str(25 * 1024 * 1024)))
_sem = asyncio.Semaphore(int(os.getenv("MAX_CONCURRENCY", "2")))


@asynccontextmanager
async def lifespan(app: FastAPI):
    app.state.http = httpx.AsyncClient()
    yield
    await app.state.http.aclose()


app = FastAPI(title="media-worker", lifespan=lifespan)


@app.get("/healthz")
async def healthz():
    return {"ok": True}


@app.post("/recognize")
async def recognize_audio(file: UploadFile = File(...)):
    data = await file.read(MAX_UPLOAD + 1)
    if not data or len(data) > MAX_UPLOAD:
        raise HTTPException(413 if data else 400, "empty or too large file")
    async with _sem:
        try:
            match = await rec.recognize(data)
        except rec.RecognizeError as e:
            log.warning("recognize failed: %s", e)
            raise HTTPException(502, str(e))
    return {"found": match is not None, **(match or {})}


class ResolveReq(BaseModel):
    url: str


@app.post("/resolve/yandex")
async def resolve_yandex(req: ResolveReq):
    try:
        return await yandex.resolve(req.url, app.state.http)
    except yandex.YandexError as e:
        log.warning("yandex resolve failed: %s (%s)", e, req.url)
        raise HTTPException(422, str(e))
    except httpx.HTTPError as e:
        raise HTTPException(502, f"yandex unreachable: {e}")
