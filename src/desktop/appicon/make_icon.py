"""生成新版（React 前端）图标：靛蓝圆角底 + 白色走势线 + 右上角小星。

已被 tools/make_app_icon.py 取代（2026-11-09 起产品图标为「观澜」）；保留此文件只为说明
本目录 appicon.png / icon.ico 的来历，跑它会把旧占位图标写回去。
和复盘版（白底蓝线）一眼能分开。输出 appicon.png（1024）与 icon.ico（256/128/64/48/32/16）。
用法：python make_icon.py
"""
from pathlib import Path

from PIL import Image, ImageDraw

HERE = Path(__file__).resolve().parent
S = 1024
BG = (79, 70, 229)        # 规范 v3 accent #4f46e5
BG2 = (99, 91, 255)       # 顶部略亮，做一点层次
WHITE = (255, 255, 255)
STAR = (255, 214, 102)


def draw(size: int) -> Image.Image:
    k = size / S
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    d = ImageDraw.Draw(img)
    r = int(220 * k)
    # 竖向渐变的圆角方块
    grad = Image.new("RGBA", (size, size))
    gd = ImageDraw.Draw(grad)
    for y in range(size):
        t = y / max(1, size - 1)
        c = tuple(int(BG2[i] * (1 - t) + BG[i] * t) for i in range(3)) + (255,)
        gd.line([(0, y), (size, y)], fill=c)
    mask = Image.new("L", (size, size), 0)
    ImageDraw.Draw(mask).rounded_rectangle([0, 0, size - 1, size - 1], radius=r, fill=255)
    img.paste(grad, (0, 0), mask)
    # 坐标轴（半透明白，单独一层再叠加，alpha 才会真正混合）
    w = max(2, int(56 * k))
    axis = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    ImageDraw.Draw(axis).line([(200 * k, 230 * k), (200 * k, 810 * k), (830 * k, 810 * k)],
                              fill=WHITE + (110,), width=w, joint="curve")
    img = Image.alpha_composite(img, axis)
    d = ImageDraw.Draw(img)
    # 走势线
    pts = [(300, 660), (440, 490), (580, 580), (760, 360)]
    d.line([(x * k, y * k) for x, y in pts], fill=WHITE, width=max(3, int(92 * k)), joint="curve")
    for x, y in (pts[0], pts[-1]):
        rr = 46 * k
        d.ellipse([x * k - rr, y * k - rr, x * k + rr, y * k + rr], fill=WHITE)
    # 右上角小星：表示新版 / AI，和走势线末端留出空隙
    cx, cy, a, b = 820 * k, 200 * k, 110 * k, 30 * k
    star = [(cx, cy - a), (cx + b, cy - b), (cx + a, cy), (cx + b, cy + b),
            (cx, cy + a), (cx - b, cy + b), (cx - a, cy), (cx - b, cy - b)]
    d.polygon(star, fill=STAR)
    return img


def main() -> None:
    big = draw(S)
    big.save(HERE / "appicon.png")
    sizes = [256, 128, 64, 48, 32, 16]
    # 每个尺寸单独绘制，小图线条不会糊
    frames = [draw(n) for n in sizes]
    frames[0].save(HERE / "icon.ico", format="ICO", sizes=[(n, n) for n in sizes],
                   append_images=frames[1:])
    print("ok", HERE / "appicon.png", HERE / "icon.ico")


if __name__ == "__main__":
    main()
