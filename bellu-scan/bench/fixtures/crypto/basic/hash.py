import hashlib

def digest(data):
    return hashlib.md5(data).hexdigest()

def digest_ok(data):
    return hashlib.sha256(data).hexdigest()
