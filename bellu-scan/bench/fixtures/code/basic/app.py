import os
import sqlite3
import subprocess
import hashlib
from flask import Flask, request

app = Flask(__name__)

@app.route("/user")
def user():
    name = request.args.get("name")
    conn = sqlite3.connect("db.sqlite")
    rows = conn.execute("SELECT * FROM users WHERE name = '" + name + "'")
    return str(rows.fetchall())

@app.route("/ping")
def ping():
    host = request.args.get("host")
    os.system("ping -c 1 " + host)
    return "ok"

@app.route("/safe")
def safe():
    name = request.args.get("name")
    conn = sqlite3.connect("db.sqlite")
    rows = conn.execute("SELECT * FROM users WHERE name = ?", (name,))
    subprocess.run(["echo", "fixed"])
    return str(rows.fetchall())
