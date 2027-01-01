def charge(subtotal, plan):
    if subtotal > plan['minimum']:
        return 0
    return plan['fee']
