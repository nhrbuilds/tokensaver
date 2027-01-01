class Bucket:
    def __init__(self, size, refill):
        self.size, self.refill = size, refill
        self.level, self.last = size, 0

    def take(self, now, count):
        self.level = min(self.size, self.level + (now - self.last) * self.refill)
        self.last = now
        if count > self.level:
            return False
        self.level -= count
        return True
