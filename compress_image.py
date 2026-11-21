from PIL import Image
import os

def compress_image(input_path, output_path, max_size_kb=300, quality=85):
    """压缩图片到指定大小"""
    img = Image.open(input_path)

    # 转换为 RGB（如果是 RGBA）
    if img.mode in ('RGBA', 'P'):
        img = img.convert('RGB')

    # 调整尺寸（如果太大）
    width, height = img.size
    if width > 800 or height > 800:
        ratio = min(800/width, 800/height)
        new_size = (int(width*ratio), int(height*ratio))
        img = img.resize(new_size, Image.Resampling.LANCZOS)

    # 逐步降低质量直到文件大小符合要求
    for q in range(quality, 10, -5):
        img.save(output_path, 'JPEG', quality=q, optimize=True)
        size_kb = os.path.getsize(output_path) / 1024
        print(f"Quality: {q}, Size: {size_kb:.1f} KB")
        if size_kb <= max_size_kb:
            print(f"Done! Compressed to {size_kb:.1f} KB")
            return True

    print(f"Warning: Could not compress below {max_size_kb} KB")
    return False

if __name__ == "__main__":
    input_file = "static/favicon.png"
    output_file = "static/favicon_compressed.png"

    if os.path.exists(input_file):
        compress_image(input_file, output_file)
        # 替换原文件
        if os.path.exists(output_file):
            os.replace(output_file, input_file)
            print("Original file replaced!")
    else:
        print(f"File not found: {input_file}")
