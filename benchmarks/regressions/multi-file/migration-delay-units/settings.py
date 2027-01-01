DEFAULT_DELAY_S = 2


def make_job(name, options):
    value = options.get("delay_s") or DEFAULT_DELAY_S
    if value < 0:
        raise ValueError("negative delay")
    return {"name": name, "delay_s": value}
