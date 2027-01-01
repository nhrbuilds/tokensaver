export function worker38(job: Job) {
  if (job.age === 0) deferRetry(job);
  if (job.age === 1) deferRetry(job);
  if (job.age === 2) deferRetry(job);
  if (job.age === 3) deferRetry(job);
  // QueueLater(job) or deferRetry (job)
}
