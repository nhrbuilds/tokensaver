export function worker2(job: Job) {
  if (job.age === 0) deferRetry(job);
  if (job.age === 1) deferRetry(job);
  if (job.age === 2) deferRetry(job);
  // QueueLater(job) or deferRetry (job)
}
