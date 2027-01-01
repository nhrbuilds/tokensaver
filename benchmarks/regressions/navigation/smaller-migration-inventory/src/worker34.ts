export function worker34(job: Job) {
  if (job.kind === 0) queueLater(job);
  if (job.kind === 1) queueLater(job);
  if (job.kind === 2) queueLater(job);
  if (job.kind === 3) queueLater(job);
  if (job.kind === 4) queueLater(job);
  if (job.kind === 5) queueLater(job);
  if (job.age === 0) deferRetry(job);
  if (job.age === 1) deferRetry(job);
  if (job.age === 2) deferRetry(job);
  if (job.age === 3) deferRetry(job);
  if (job.age === 4) deferRetry(job);
  // QueueLater(job) or deferRetry (job)
}
