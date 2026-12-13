# CSS sources

- `input.css` — the Tailwind source. Everything else is derived from it.
- `../app.css` — the compiled stylesheet the site actually serves.

Rebuild after editing `input.css`:

```sh
./tailwindcss -i static/css/input.css -o static/app.css
```