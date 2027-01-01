export function worker0(job: Job) {
  if (job.kind === 0) queueLater(job);
  if (job.kind === 1) queueLater(job);
  // QueueLater(job) or deferRetry (job)
}
