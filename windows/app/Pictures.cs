using System;
using System.IO;
using System.Linq;
using System.Windows;
using System.Windows.Media;
using System.Windows.Media.Imaging;

namespace Maple
{
    /// <summary>Pictures with the QR code of a link: a file, or one that was copied.</summary>
    static class Pictures
    {
        public const string Filter = "|*.png;*.jpg;*.jpeg;*.webp;*.bmp;*.gif;*.heic;*.tif;*.tiff";

        /// <summary>The picture in the clipboard, or null.</summary>
        public static BitmapSource Copied()
        {
            if (Clipboard.ContainsFileDropList()) return Clipboard.GetFileDropList().Cast<string>().Select(Open).FirstOrDefault(p => p != null);
            return Clipboard.ContainsImage() ? Clipboard.GetImage() : null;
        }

        /// <summary>The picture in a file, or null.</summary>
        public static BitmapSource Open(string file)
        {
            try
            {
                using (var s = File.OpenRead(file)) return BitmapDecoder.Create(s, BitmapCreateOptions.IgnoreColorProfile, BitmapCacheOption.OnLoad).Frames[0];
            }
            catch (Exception) { return null; } // not a picture, or one that this Windows cannot read
        }

        /// <summary>The brightness of every pixel, at most 2200 in a line.</summary>
        public static byte[] Grey(BitmapSource picture, out int width, out int height)
        {
            double scale = Math.Min(1, 2200.0 / Math.Max(picture.PixelWidth, picture.PixelHeight));
            if (scale < 1) picture = new TransformedBitmap(picture, new ScaleTransform(scale, scale));
            picture = new FormatConvertedBitmap(picture, PixelFormats.Pbgra32, null, 0);
            (width, height) = (picture.PixelWidth, picture.PixelHeight);
            var pixels = new byte[width * height * 4];
            picture.CopyPixels(pixels, width * 4, 0);
            // some codes are black on nothing: they get white paper. A copied picture may say that all of it is nothing.
            bool paper = false;
            for (int i = 3; i < pixels.Length && !paper; i += 4) paper = pixels[i] != 0;
            var grey = new byte[width * height];
            for (int i = 0; i < grey.Length; i++)
            {
                int p = i * 4, light = (pixels[p] * 29 + pixels[p + 1] * 150 + pixels[p + 2] * 77) >> 8;
                grey[i] = (byte)Math.Min(255, light + (paper ? 255 - pixels[p + 3] : 0));
            }
            return grey;
        }
    }
}
