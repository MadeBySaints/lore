#!/usr/bin/env python3
"""Compare BM25 with a local embedding model on a project's real memory.

This is a development tool, not part of the Lore binary. It reads
.lore/state.json and calls a local Ollama; no text leaves the machine. The
queries and targets below are the small evaluation set documented in
docs/semantic-search.md.

    python bin/eval-semantic.py --project . --model embeddinggemma:latest
"""

import argparse
import json
import math
import os
import re
import sys
import time
import urllib.request

QUERIES = [
    ("keep memory safe when several tools write at once", "note:3"),
    ("chats that ran in the cloud have no local record", "note:5"),
    ("does closing the window stop the background process", "note:0"),
    ("tool to connect notes into a knowledge graph", "session:16"),
    ("build target for non-Windows machines", "session:9"),
    ("why is the model picker cut off", "session:1"),
    ("what did the release review change", "note:7"),
]

STOP = set(
    "a an the and or of to in on for with is are was were be been it its this that "
    "these those do does did how what why when where which who i my we our you your".split()
)
WORD = re.compile(r"[a-z0-9_.]+")


def documents(state):
    docs = []
    for i, note in enumerate(state.get("notes", [])):
        docs.append((f"note:{i}", note.get("text", "")))
    for i, session in enumerate(state.get("sessions", [])):
        text = " ".join(
            [session.get("title", "")]
            + session.get("asked", [])[:4]
            + [session.get("did", "")]
            + session.get("files", [])[:10]
        )
        docs.append((f"session:{i}", text))
    return docs


def tokens(text):
    return [w for w in WORD.findall(text.lower()) if w not in STOP and len(w) > 1]


def bm25(docs):
    corpus = [tokens(text) for _, text in docs]
    avg = sum(len(d) for d in corpus) / max(1, len(corpus))
    df = {}
    for d in corpus:
        for w in set(d):
            df[w] = df.get(w, 0) + 1

    def rank(query):
        q = tokens(query)
        scores = []
        for d in corpus:
            score = 0.0
            for w in q:
                if w not in df:
                    continue
                tf = d.count(w)
                idf = math.log(1 + (len(corpus) - df[w] + 0.5) / (df[w] + 0.5))
                score += idf * tf * (2.5) / (tf + 1.5 * (1 - 0.75 + 0.75 * len(d) / avg))
            scores.append(score)
        return sorted(range(len(docs)), key=lambda i: scores[i], reverse=True)

    return rank


def embed(endpoint, model, inputs):
    body = json.dumps({"model": model, "input": inputs}).encode()
    request = urllib.request.Request(
        endpoint.rstrip("/") + "/api/embed",
        data=body,
        headers={"Content-Type": "application/json"},
    )
    with urllib.request.urlopen(request, timeout=300) as response:
        return json.load(response)["embeddings"]


def cosine(a, b):
    dot = sum(x * y for x, y in zip(a, b))
    na = math.sqrt(sum(x * x for x in a))
    nb = math.sqrt(sum(y * y for y in b))
    return dot / (na * nb)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", default=".", help="project root with .lore/state.json")
    parser.add_argument("--model", default="embeddinggemma:latest", help="Ollama embedding model")
    parser.add_argument("--ollama", default="http://127.0.0.1:11434", help="Ollama base URL")
    args = parser.parse_args()

    state_path = os.path.join(args.project, ".lore", "state.json")
    with open(state_path, encoding="utf-8") as handle:
        state = json.load(handle)
    docs = documents(state)

    started = time.time()
    vectors = []
    for start in range(0, len(docs), 8):
        vectors.extend(embed(args.ollama, args.model, [text for _, text in docs[start : start + 8]]))
    embed_ms = (time.time() - started) * 1000

    lexical_rank = bm25(docs)
    lexical_hits = 0
    embedding_hits = 0
    print(f"docs={len(docs)} dim={len(vectors[0])} index_bytes={len(docs) * len(vectors[0]) * 4} embed_ms={embed_ms:.0f}")
    for query, target in QUERIES:
        order = lexical_rank(query)
        lex = [docs[i][0] for i in order].index(target) + 1
        started = time.time()
        query_vector = embed(args.ollama, args.model, [query])[0]
        query_ms = (time.time() - started) * 1000
        ranked = sorted(range(len(docs)), key=lambda i: cosine(query_vector, vectors[i]), reverse=True)
        emb = [docs[i][0] for i in ranked].index(target) + 1
        lexical_hits += lex <= 3
        embedding_hits += emb <= 3
        print(f"{query!r} target={target} bm25={lex} embed={emb} query_ms={query_ms:.0f}")
    print(f"top3 bm25={lexical_hits}/{len(QUERIES)} embed={embedding_hits}/{len(QUERIES)}")
    if len(docs) < 20:
        print("warning: a small bank makes the ranks noisy; keep the result labelled as a sample", file=sys.stderr)


if __name__ == "__main__":
    main()
