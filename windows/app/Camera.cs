using System;
using System.Runtime.InteropServices;
using System.Threading;

namespace Maple
{
    /// <summary>
    /// Grey pictures from the webcam, through Media Foundation, which is part of Windows. A dozen of its methods is all
    /// that is needed, so they are called by their place in the table of their COM object.
    /// </summary>
    sealed unsafe class Camera
    {
        readonly string file;
        readonly Action<byte[], int, int> seen;
        readonly Action<string> failed;
        volatile bool stopped;

        /// <summary>
        /// <paramref name="seen"/> and <paramref name="failed"/> (with a code for Words.Problem) are called on the thread of
        /// the camera. <paramref name="file"/> is a film to look at instead, for tests.
        /// </summary>
        public Camera(string file, Action<byte[], int, int> seen, Action<string> failed)
        {
            (this.file, this.seen, this.failed) = (file, seen, failed);
            new Thread(Run) { IsBackground = true, Name = "camera" }.Start();
        }

        public void Stop() => stopped = true;

        void Run()
        {
            string problem = "";
            bool ready = false;
            try
            {
                Check(MFStartup(0x20070, 1));
                ready = true;
                if (file != null) problem = Film();
                else problem = Webcams();
            }
            catch (Exception e) { problem = Reason(e); }
            finally { if (ready) MFShutdown(); }
            if (problem != "" && !stopped) failed(problem);
        }

        string Film()
        {
            var o = new Objects();
            try
            {
                Check(MFCreateSourceReaderFromURL(file, Settings(o), out IntPtr reader));
                Read(o, o.Keep(reader));
                return "";
            }
            finally { o.Dispose(); }
        }

        /// <summary>The first camera that gives a picture.</summary>
        string Webcams()
        {
            var o = new Objects();
            try
            {
                Check(MFCreateAttributes(out IntPtr wanted, 1));
                SetGuid(o.Keep(wanted), SourceType, VideoCapture);
                Check(MFEnumDeviceSources(wanted, out IntPtr* list, out uint count));
                for (uint i = 0; i < count; i++) o.Keep(list[i]);
                string problem = "nocamera";
                for (uint i = 0; i < count && !stopped; i++)
                {
                    var one = new Objects();
                    try
                    {
                        Guid type = MediaSource;
                        IntPtr source;
                        Check(((delegate* unmanaged[Stdcall]<IntPtr, Guid*, IntPtr*, int>)Method(list[i], 33))(list[i], &type, &source));
                        Check(MFCreateSourceReaderFromMediaSource(one.Keep(source), Settings(one), out IntPtr reader));
                        Read(one, one.Keep(reader)); // until it is stopped
                        return "";
                    }
                    catch (Exception e) { if (problem == "nocamera" || problem == "camera") problem = Reason(e); }
                    finally
                    {
                        one.Dispose();
                        ((delegate* unmanaged[Stdcall]<IntPtr, int>)Method(list[i], 34))(list[i]); // switches the camera off
                    }
                }
                Marshal.FreeCoTaskMem((IntPtr)list);
                return problem;
            }
            finally { o.Dispose(); }
        }

        /// <summary>The reader may convert what the camera gives, which is mostly JPEG or YUY2.</summary>
        static IntPtr Settings(Objects o)
        {
            Check(MFCreateAttributes(out IntPtr settings, 1));
            SetNumber(o.Keep(settings), VideoProcessing, 1);
            return settings;
        }

        void Read(Objects o, IntPtr reader)
        {
            const uint video = 0xFFFFFFFC;
            var native = (delegate* unmanaged[Stdcall]<IntPtr, uint, uint, IntPtr*, int>)Method(reader, 5);
            var current = (delegate* unmanaged[Stdcall]<IntPtr, uint, IntPtr*, int>)Method(reader, 6);
            var use = (delegate* unmanaged[Stdcall]<IntPtr, uint, IntPtr, IntPtr, int>)Method(reader, 7);
            var sample = (delegate* unmanaged[Stdcall]<IntPtr, uint, uint, uint*, uint*, long*, IntPtr*, int>)Method(reader, 9);

            // sharp enough to read a code, small enough to be quick, and not a slide show
            IntPtr type, best = IntPtr.Zero;
            double least = double.MaxValue;
            for (uint i = 0; native(reader, video, i, &type) >= 0; i++)
            {
                o.Keep(type);
                long rate = GetLong(type, FrameRate);
                double off = Math.Abs((GetLong(type, FrameSize) >> 32) - 1280) + ((rate >> 32) < 14 * (uint)rate ? 2000 : 0);
                if (off < least) (best, least) = (type, off);
            }
            if (best != IntPtr.Zero) use(reader, video, IntPtr.Zero, best);
            Check(MFCreateMediaType(out IntPtr rgb));
            SetGuid(o.Keep(rgb), MajorType, Video);
            SetGuid(rgb, SubType, Rgb32);
            Check(use(reader, video, IntPtr.Zero, rgb));

            int width = 0, height = 0, stride = 0;
            while (!stopped)
            {
                uint stream, flags;
                long time;
                IntPtr picture;
                Check(sample(reader, video, 0, &stream, &flags, &time, &picture));
                try
                {
                    if ((flags & 3) != 0 && file != null) return; // the film is over
                    if ((flags & 3) != 0) throw new InvalidOperationException("the camera is gone");
                    if (width == 0 || (flags & 0x20) != 0)
                    {
                        Check(current(reader, video, &type));
                        long size = GetLong(o.Keep(type), FrameSize);
                        (width, height, stride) = ((int)(size >> 32), (int)size, GetNumber(type, DefaultStride));
                        if (stride == 0) stride = width * 4;
                    }
                    if (picture != IntPtr.Zero) Show(picture, width, height, stride);
                }
                finally { if (picture != IntPtr.Zero) Marshal.Release(picture); }
            }
        }

        void Show(IntPtr picture, int width, int height, int stride)
        {
            IntPtr buffer;
            Check(((delegate* unmanaged[Stdcall]<IntPtr, IntPtr*, int>)Method(picture, 41))(picture, &buffer));
            try
            {
                byte* data;
                uint most, length;
                Check(((delegate* unmanaged[Stdcall]<IntPtr, byte**, uint*, uint*, int>)Method(buffer, 3))(buffer, &data, &most, &length));
                try
                {
                    if (length < (long)Math.Abs(stride) * height) return;
                    if (stride < 0) data -= (long)stride * (height - 1); // the last line comes first
                    int step = width > 1500 ? 2 : 1;
                    var grey = new byte[(width / step) * (height / step)];
                    int i = 0;
                    for (int y = 0; y < height / step; y++)
                    {
                        byte* line = data + (long)y * step * stride + 1; // green is nearly the brightness
                        for (int x = 0; x < width / step; x++) grey[i++] = line[x * step * 4];
                    }
                    if (!stopped) seen(grey, width / step, height / step);
                }
                finally { ((delegate* unmanaged[Stdcall]<IntPtr, int>)Method(buffer, 4))(buffer); }
            }
            finally { Marshal.Release(buffer); }
        }

        static string Reason(Exception e) => (uint)Marshal.GetHRForException(e) == 0x80070005 ? "cameraoff" : "camera";

        // ------------------------------------------------------------------------------------------ Media Foundation

        /// <summary>Holds COM objects until the end.</summary>
        class Objects : IDisposable
        {
            readonly System.Collections.Generic.Stack<IntPtr> all = new System.Collections.Generic.Stack<IntPtr>();
            public IntPtr Keep(IntPtr o) { all.Push(o); return o; }
            public void Dispose() { while (all.Count > 0) Marshal.Release(all.Pop()); }
        }

        static void* Method(IntPtr o, int place) => (*(void***)o)[place];
        static void Check(int result) => Marshal.ThrowExceptionForHR(result);

        // IMFAttributes, which media types are too
        static void SetGuid(IntPtr o, Guid key, Guid value) => Check(((delegate* unmanaged[Stdcall]<IntPtr, Guid*, Guid*, int>)Method(o, 24))(o, &key, &value));
        static void SetNumber(IntPtr o, Guid key, uint value) => Check(((delegate* unmanaged[Stdcall]<IntPtr, Guid*, uint, int>)Method(o, 21))(o, &key, value));

        static int GetNumber(IntPtr o, Guid key)
        {
            int value = 0;
            ((delegate* unmanaged[Stdcall]<IntPtr, Guid*, int*, int>)Method(o, 7))(o, &key, &value);
            return value;
        }

        /// <summary>Two numbers in one: width and height, or a fraction.</summary>
        static long GetLong(IntPtr o, Guid key)
        {
            long value = 0;
            ((delegate* unmanaged[Stdcall]<IntPtr, Guid*, long*, int>)Method(o, 8))(o, &key, &value);
            return value;
        }

        static readonly Guid SourceType = new Guid("c60ac5fe-252a-478f-a0ef-bc8fa5f7cad3");
        static readonly Guid VideoCapture = new Guid("8ac3587a-4ae7-42d8-99e0-0a6013eef90f");
        static readonly Guid MediaSource = new Guid("279a808d-aec7-40c8-9c6b-a6b492c78a66");
        static readonly Guid VideoProcessing = new Guid("fb394f3d-ccf1-42ee-bbb3-f9b845d5681d");
        static readonly Guid MajorType = new Guid("48eba18e-f8c9-4687-bf11-0a74c9f96a8f");
        static readonly Guid SubType = new Guid("f7e34c9a-42e8-4714-b74b-cb29d72c35e5");
        static readonly Guid Video = new Guid("73646976-0000-0010-8000-00aa00389b71");
        static readonly Guid Rgb32 = new Guid("00000016-0000-0010-8000-00aa00389b71");
        static readonly Guid FrameSize = new Guid("1652c33d-d6b2-4012-b834-72030849a37d");
        static readonly Guid FrameRate = new Guid("c459a2e8-3d2c-4e44-b132-fee5156c7bb0");
        static readonly Guid DefaultStride = new Guid("644b4e48-1e02-4516-b0eb-c01ca9d49ac6");

        [DllImport("mfplat.dll")] static extern int MFStartup(uint version, uint flags);
        [DllImport("mfplat.dll")] static extern int MFShutdown();
        [DllImport("mfplat.dll")] static extern int MFCreateAttributes(out IntPtr attributes, uint size);
        [DllImport("mfplat.dll")] static extern int MFCreateMediaType(out IntPtr type);
        [DllImport("mf.dll")] static extern int MFEnumDeviceSources(IntPtr attributes, out IntPtr* list, out uint count);
        [DllImport("mfreadwrite.dll")] static extern int MFCreateSourceReaderFromMediaSource(IntPtr source, IntPtr attributes, out IntPtr reader);
        [DllImport("mfreadwrite.dll")] static extern int MFCreateSourceReaderFromURL([MarshalAs(UnmanagedType.LPWStr)] string url, IntPtr attributes, out IntPtr reader);
    }
}
