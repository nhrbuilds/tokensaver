class Ring:
    def __init__(self):
        self.items = []
        self.dropped = 0

    def push(self, value):
        if value in self.items:
            self.items.remove(value)
        self.items.append(value)
        if len(self.items) > 3:
            self.items.pop(0)
            self.dropped += 1

    def pop(self):
        if not self.items:
            return -1
        return self.items.pop()
