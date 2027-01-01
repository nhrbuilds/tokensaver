def pending(job):
    return job["delay_s"] > 0
