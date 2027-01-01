def enqueue(job, schedule):
    return schedule(job["name"], job["delay_s"] * 1000)
