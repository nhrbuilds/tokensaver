export function worker30(job: Job) {
  if (job.age === 0) deferRetry(job);
  // QueueLater(job) or deferRetry (job)
}
