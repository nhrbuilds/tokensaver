def _wire_ms(value):
    if not isinstance(value, int) or value < 0:
        raise ValueError("invalid delay_s")
    return value * 1000


def encode(job):
    return {"name": job["name"], "delay_s": job["delay_s"]}


def decode(row):
    return {"name": row["name"], "delay_s": row["delay_s"]}
