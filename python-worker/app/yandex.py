"""Определяет по ссылке на трек Яндекс.Музыки исполнителя и название по метаданным страницы."""
import json
import re

import httpx
from bs4 import BeautifulSoup

YANDEX_TRACK_RE = re.compile(
    r"^https?://music\.yandex\.(?:ru|com|by|kz|uz)/(?:album/\d+/)?track/\d+", re.I
)
_SUFFIX_RE = re.compile(
    r"\s*[\-–—|•·]?\s*(?:слушать онлайн.*|слушать.*|на яндекс\.? ?музыке.*|яндекс\.? ?музыка.*|"
    r"listen online.*|yandex music.*)$",
    re.I,
)
_SEPARATORS = (" — ", " – ", " - ", " • ", " · ")


class YandexError(Exception):
    pass


def _clean(s: str) -> str:
    return " ".join(_SUFFIX_RE.sub("", s or "").split())


def _from_ld_json(soup: BeautifulSoup):
    for tag in soup.find_all("script", type="application/ld+json"):
        try:
            data = json.loads(tag.string or "")
        except ValueError:
            continue
        for item in data if isinstance(data, list) else [data]:
            if not isinstance(item, dict) or item.get("@type") != "MusicRecording":
                continue
            artist = item.get("byArtist")
            if isinstance(artist, list):
                artist = artist[0] if artist else None
            if isinstance(artist, dict):
                artist = artist.get("name")
            if item.get("name") and artist:
                return str(artist), str(item["name"])
    return None


def _meta(soup: BeautifulSoup, prop: str) -> str:
    tag = soup.find("meta", attrs={"property": prop}) or soup.find("meta", attrs={"name": prop})
    return (tag.get("content") or "").strip() if tag else ""


def parse_html(html: str) -> dict:
    soup = BeautifulSoup(html, "html.parser")

    found = _from_ld_json(soup)
    if found:
        artist, title = _clean(found[0]), _clean(found[1])
        return {"artist": artist, "title": title, "query": f"{artist} {title}"}

    og_title = _clean(_meta(soup, "og:title") or (soup.title.string if soup.title else ""))
    if not og_title:
        raise YandexError("no og:title in page")

    artist, title = "", og_title
    for sep in _SEPARATORS:
        if sep in og_title:
            # Яндекс непоследовательно выдаёт порядок ("Название — Исполнитель" / "Исполнитель — Название");
            # поисковый движок на Go и ключ трека не зависят от порядка, поэтому подходит любой.
            title, artist = (p.strip() for p in og_title.split(sep, 1))
            break
    if not artist:
        desc = _meta(soup, "og:description")
        parts = [p.strip() for p in re.split(r"[•·]", desc) if p.strip()]
        if parts:
            artist = parts[0]
    return {"artist": artist, "title": title, "query": " ".join(f"{artist} {title}".split())}


async def resolve(url: str, client: httpx.AsyncClient) -> dict:
    if not YANDEX_TRACK_RE.match(url):
        raise YandexError("not a Yandex Music track url")
    resp = await client.get(
        url,
        headers={
            "User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 "
            "(KHTML, like Gecko) Chrome/124.0 Safari/537.36",
            "Accept-Language": "ru,en;q=0.8",
        },
        follow_redirects=True,
        timeout=10,
    )
    if "showcaptcha" in str(resp.url) or "captcha" in resp.text[:4000].lower():
        raise YandexError("yandex asked for a captcha")
    if resp.status_code != 200:
        raise YandexError(f"yandex status {resp.status_code}")
    return parse_html(resp.text[:1_500_000])
