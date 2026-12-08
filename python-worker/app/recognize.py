"""Извлечение аудиофрагмента (ffmpeg) + распознавание через Shazam (shazamio)."""
import asyncio
import os
import tempfile

from shazamio import Shazam

SNIPPET_SECONDS = int(os.getenv("SNIPPET_SECONDS", "15"))
FFMPEG_TIMEOUT = 30
RECOGNIZE_TIMEOUT = 30


class RecognizeError(Exception):
    pass


async def extract_snippet(src: str, dst: str) -> None:
    """Берёт первые N секунд как моно wav 44.1 кГц; у кружков отбрасывает видеодорожку."""
    proc = await asyncio.create_subprocess_exec(
        "ffmpeg", "-nostdin", "-y", "-loglevel", "error",
        "-i", src, "-vn", "-t", str(SNIPPET_SECONDS),
        "-ac", "1", "-ar", "44100", "-f", "wav", dst,
        stdout=asyncio.subprocess.DEVNULL, stderr=asyncio.subprocess.PIPE,
    )
    try:
        _, err = await asyncio.wait_for(proc.communicate(), FFMPEG_TIMEOUT)
    except asyncio.TimeoutError:
        proc.kill()
        raise RecognizeError("ffmpeg timeout")
    if proc.returncode != 0 or not os.path.getsize(dst):
        raise RecognizeError(f"ffmpeg failed: {err.decode(errors='ignore')[:200]}")


async def recognize(data: bytes) -> dict | None:
    """Возвращает {artist, title, shazam_url} или None, если Shazam ничего не нашёл."""
    with tempfile.TemporaryDirectory(prefix="rec_") as tmp:
        src, dst = os.path.join(tmp, "in.bin"), os.path.join(tmp, "snippet.wav")
        with open(src, "wb") as f:
            f.write(data)
        await extract_snippet(src, dst)
        try:
            result = await asyncio.wait_for(Shazam().recognize(dst), RECOGNIZE_TIMEOUT)
        except asyncio.TimeoutError:
            raise RecognizeError("shazam timeout")
        except Exception as e:  # shazamio выбрасывает разные ошибки при проблемах с сетью и форматом
            raise RecognizeError(f"shazam error: {e}")

    track = (result or {}).get("track")
    if not track or not track.get("title"):
        return None
    return {
        "artist": track.get("subtitle", ""),
        "title": track["title"],
        "shazam_url": track.get("url", ""),
    }
