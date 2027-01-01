using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Media;
using System.Windows.Media.Animation;

namespace Maple
{
    /// <summary>
    /// The connect button. Its seven veins are the seven paths out of the country: they light up in turn while the app
    /// looks for one, the chosen vein turns gold, and light runs down it whenever data really flows.
    /// </summary>
    class Leaf : FrameworkElement
    {
        /// <summary>A line that can be drawn in part.</summary>
        class Strand
        {
            readonly List<Point> points = new List<Point>();
            readonly List<double> at = new List<double> { 0 };
            public double Length => at[at.Count - 1];

            public Strand(string data)
            {
                foreach (var figure in Geometry.Parse(data).GetFlattenedPathGeometry(.1, ToleranceType.Absolute).Figures)
                {
                    points.Add(figure.StartPoint);
                    foreach (var s in figure.Segments)
                        if (s is PolyLineSegment many) points.AddRange(many.Points);
                        else if (s is LineSegment one) points.Add(one.Point);
                }
                for (int i = 1; i < points.Count; i++) at.Add(at[i - 1] + (points[i] - points[i - 1]).Length);
            }

            public Geometry Piece(double from, double to)
            {
                from = Math.Max(0, from);
                to = Math.Min(Length, to);
                var g = new StreamGeometry();
                if (to - from < .01) return g;
                using (var c = g.Open())
                {
                    c.BeginFigure(Point(from), false, false);
                    for (int i = 0; i < points.Count; i++) if (at[i] > from && at[i] < to) c.LineTo(points[i], true, true);
                    c.LineTo(Point(to), true, true);
                }
                return g;
            }

            Point Point(double d)
            {
                int i = 1;
                while (i < points.Count - 1 && at[i] < d) i++;
                return points[i - 1] + (points[i] - points[i - 1]) * ((d - at[i - 1]) / Math.Max(.0001, at[i] - at[i - 1]));
            }
        }

        static readonly Geometry Body = Geometry.Parse(LeafShape.Body);
        static readonly Strand[] Veins = LeafShape.Veins.Select(v => new Strand(v)).ToArray();
        static readonly Strand Stem = new Strand(LeafShape.Stem);
        static readonly int[] SweepOrder = { 6, 4, 2, 0, 1, 3, 5 }; // from the left edge to the right one

        static DependencyProperty Number(string name) =>
            DependencyProperty.Register(name, typeof(double), typeof(Leaf), new FrameworkPropertyMetadata(0.0, FrameworkPropertyMetadataOptions.AffectsRender));
        static readonly DependencyProperty Sweep = Number("Sweep"), Run = Number("Run"), Grown = Number("Grown");

        readonly Look look;
        Phase phase;
        int active = -1;
        bool[] dead = new bool[0];
        bool busy, sweeping, running;

        public Leaf(Look look)
        {
            this.look = look;
            FlowDirection = FlowDirection.LeftToRight; // a leaf has no reading direction
            IsVisibleChanged += (s, e) => Animate();
        }

        /// <summary>One entry per path; the vein of path i is i modulo 7.</summary>
        public void Show(Phase phase, int active, bool[] dead, bool busy)
        {
            active = phase == Phase.On && active >= 0 ? active % Veins.Length : -1;
            if (this.phase == phase && this.active == active && this.busy == busy && this.dead.SequenceEqual(dead)) return;
            if (active != this.active)
            {
                BeginAnimation(Grown, null);
                SetValue(Grown, active < 0 ? 0.0 : 1.0);
                if (active >= 0 && Look.Motion)
                    BeginAnimation(Grown, new DoubleAnimation(0, 1, TimeSpan.FromMilliseconds(800)) { EasingFunction = new CubicEase { EasingMode = EasingMode.EaseOut } });
            }
            (this.phase, this.active, this.dead, this.busy) = (phase, active, dead, busy);
            Animate();
            InvalidateVisual();
        }

        void Animate()
        {
            bool sweep = IsVisible && (phase == Phase.Starting || phase == Phase.Searching);
            bool run = IsVisible && active >= 0 && busy && Look.Motion;
            if (sweep != sweeping) Loop(Sweep, sweeping = sweep, Veins.Length, 1900);
            if (run != running) Loop(Run, running = run, 1, 1150);
        }

        void Loop(DependencyProperty property, bool on, double to, int ms) =>
            BeginAnimation(property, on ? new DoubleAnimation(0, to, TimeSpan.FromMilliseconds(ms)) { RepeatBehavior = RepeatBehavior.Forever } : null);

        protected override Size MeasureOverride(Size available)
        {
            double side = Math.Min(available.Width, available.Height);
            return double.IsInfinity(side) ? new Size(300, 300) : new Size(side, side);
        }

        protected override void OnRender(DrawingContext d)
        {
            double k = Math.Min(ActualWidth, ActualHeight) / 200;
            d.DrawRectangle(Brushes.Transparent, null, new Rect(RenderSize)); // the whole square can be clicked
            d.PushTransform(new TranslateTransform((ActualWidth - 200 * k) / 2, (ActualHeight - 200 * k) / 2));
            d.PushTransform(new ScaleTransform(k, k));
            foreach (double r in new[] { 100.0, 84.0 }) // the leaf lies on a soft disc
            {
                d.PushOpacity(.45);
                d.DrawEllipse(look["Plate"], null, new Point(100, 100), r, r);
                d.Pop();
            }
            d.PushTransform(new ScaleTransform(.74, .74, 100, 100));
            d.DrawGeometry(look["Leaf"], null, Body);
            double sweep = (double)GetValue(Sweep);
            for (int i = 0; i < Veins.Length; i++)
            {
                Line(d, Veins[i].Piece(0, Veins[i].Length), "Vein", 2.6, phase == Phase.On && i < dead.Length && dead[i] ? .4 : 1);
                if (!sweeping) continue;
                double gap = Math.Abs(sweep - Array.IndexOf(SweepOrder, i));
                gap = Math.Min(gap, Veins.Length - gap);
                if (gap < 1.3) Line(d, Veins[i].Piece(0, Veins[i].Length), "Live", 4.4, 1 - gap / 1.3);
            }
            Line(d, Stem.Piece(0, Stem.Length), "Vein", 2.6, 1);
            double grown = (double)GetValue(Grown);
            if (active >= 0 && grown > 0)
            {
                var vein = Veins[active];
                Line(d, Stem.Piece(0, Stem.Length), "Live", 4.8, grown);
                Line(d, vein.Piece(0, vein.Length * grown), "Live", 4.8, 1);
                if (running && grown == 1)
                {
                    // a short light from the tip of the vein down the stem: from the server to this computer
                    double head = (double)GetValue(Run) * (vein.Length + Stem.Length + 26), tail = head - 26;
                    Line(d, vein.Piece(vein.Length - head, vein.Length - tail), null, 4.8, 1);
                    Line(d, Stem.Piece(tail - vein.Length, head - vein.Length), null, 4.8, 1);
                }
            }
            d.Pop();
            d.Pop();
            d.Pop();
        }

        void Line(DrawingContext d, Geometry g, string color, double width, double opacity)
        {
            d.PushOpacity(opacity);
            d.DrawGeometry(null, new Pen(color == null ? Brushes.White : look[color], width) { StartLineCap = PenLineCap.Round, EndLineCap = PenLineCap.Round }, g);
            d.Pop();
        }
    }

    /// <summary>
    /// The flag of the country that the connection goes through, faded into the green around the leaf. The leaf itself is the
    /// one of the Canadian flag. Drawn once: no picture, and nothing that keeps moving.
    /// </summary>
    class Flag : FrameworkElement
    {
        string site = "";
        bool right;

        public Flag()
        {
            FlowDirection = FlowDirection.LeftToRight;
            IsHitTestVisible = false;
            ClipToBounds = true;
            Opacity = 0;
        }

        /// <summary>right: the leaf is on the right side, in languages written from the right.</summary>
        public void Show(string to, bool right)
        {
            bool known = to == "de" || to == "ca";
            if (known && (to != site || right != this.right)) { (site, this.right) = (to, right); InvalidateVisual(); }
            if (known == shown) return;
            shown = known;
            BeginAnimation(OpacityProperty, new DoubleAnimation(known ? Look.Night ? .75 : 1 : 0, TimeSpan.FromMilliseconds(!Look.Motion ? 0 : known ? 700 : 300)));
        }
        bool shown;

        protected override void OnRender(DrawingContext d)
        {
            double w = ActualWidth, h = ActualHeight, high = 430;
            if (site == "" || w <= 0) return;
            var middle = new Point(right ? w - 202 : 202, 236);
            double top = middle.Y - high / 2, far = w;
            Brush Faded(byte r, byte g, byte b, double alpha)
            {
                Color full = Color.FromArgb((byte)(255 * alpha), r, g, b), none = Color.FromArgb(0, r, g, b);
                var brush = new RadialGradientBrush
                {
                    MappingMode = BrushMappingMode.Absolute, Center = middle, GradientOrigin = middle, RadiusX = 400, RadiusY = 262,
                    GradientStops = { new GradientStop(full, 0), new GradientStop(full, .5), new GradientStop(none, 1) },
                };
                brush.Freeze();
                return brush;
            }
            void Part(Brush brush, IEnumerable<Point> one, IEnumerable<Point> other)
            {
                var g = new StreamGeometry();
                using (var c = g.Open())
                {
                    c.BeginFigure(one.First(), true, true);
                    c.PolyLineTo(one.Skip(1).Concat(other.Reverse()).ToList(), false, true);
                }
                g.Freeze();
                d.DrawGeometry(brush, null, g);
            }
            if (site == "de")
            {
                // the stripes wave a little
                IEnumerable<Point> Line(double part) => Enumerable.Range(0, 49).Select(i => new Point(w * i / 48, top + high * part - 13 * Math.Sin(2 * Math.PI * 1.6 * i / 48 + .4))).ToList();
                Part(Faded(17, 17, 17, .6), Line(-.3), Line(1 / 3.0));
                Part(Faded(221, 0, 0, .62), Line(1 / 3.0), Line(2 / 3.0));
                Part(Faded(255, 196, 0, .74), Line(2 / 3.0), Line(1.3));
                return;
            }
            IEnumerable<Point> Edge(double x) => Enumerable.Range(0, 33).Select(i => new Point(x + 6 * Math.Sin(5.0 * i / 32), h * i / 32)).ToList();
            Part(Faded(216, 6, 33, .64), Edge(middle.X - far), Edge(middle.X - 134));
            Part(Faded(255, 255, 255, .32), Edge(middle.X - 134), Edge(middle.X + 134));
            Part(Faded(216, 6, 33, .64), Edge(middle.X + 134), Edge(middle.X + far));
        }
    }

    /// <summary>The water at the foot of the window: its waves are the real download speed of the last minute.</summary>
    class Water : FrameworkElement
    {
        const int Seconds = 60;
        const double Calm = 84, Highest = 62;
        static readonly DependencyProperty Shift = DependencyProperty.Register("Shift", typeof(double), typeof(Water), new FrameworkPropertyMetadata(1.0, FrameworkPropertyMetadataOptions.AffectsRender));
        static readonly DependencyProperty Level = DependencyProperty.Register("Level", typeof(double), typeof(Water), new FrameworkPropertyMetadata(0.0, FrameworkPropertyMetadataOptions.AffectsRender));

        readonly Look look;
        readonly double[] rates = new double[Seconds + 3]; // the newest is last, still outside the window
        double scale = 1, before = 1, level;

        public Water(Look look)
        {
            this.look = look;
            FlowDirection = FlowDirection.LeftToRight;
            IsHitTestVisible = false;
            Height = Calm + Highest + 6;
        }

        /// <summary>What stands above the water: it moves up when the water comes.</summary>
        public readonly TranslateTransform Lift = new TranslateTransform(0, Depth);
        const double Depth = 44;

        /// <summary>0 = gone, 1 = connected.</summary>
        public void Rise(double to)
        {
            if (level == to) return;
            level = to;
            double y = Depth * (1 - to);
            Lift.BeginAnimation(TranslateTransform.YProperty, new DoubleAnimation(y, TimeSpan.FromMilliseconds(Look.Motion ? 900 : 0)) { EasingFunction = new CubicEase { EasingMode = EasingMode.EaseInOut } });
            if (Look.Motion) BeginAnimation(Level, new DoubleAnimation(to, TimeSpan.FromMilliseconds(900)) { EasingFunction = new CubicEase { EasingMode = EasingMode.EaseInOut } });
            else SetValue(Level, to);
        }

        /// <summary>Once a second.</summary>
        public void Push(double rate)
        {
            Array.Copy(rates, 1, rates, 0, rates.Length - 1);
            rates[rates.Length - 1] = rate;
            before = scale;
            scale = Math.Max(400_000, rates.Max());
            if (Look.Motion && IsVisible) BeginAnimation(Shift, new DoubleAnimation(0, 1, TimeSpan.FromSeconds(1.02)));
        }

        public void Clear() => Array.Clear(rates, 0, rates.Length);

        protected override void OnRender(DrawingContext d)
        {
            double up = (double)GetValue(Level), shift = (double)GetValue(Shift), w = ActualWidth, h = ActualHeight;
            if (up <= .001 || w <= 0) return;
            double top = before + (scale - before) * shift, step = w / Seconds;
            var p = new Point[rates.Length];
            for (int i = 0; i < p.Length; i++)
                p[i] = new Point((i - 1 + (1 - shift)) * step, h - up * Calm - up * Highest * Math.Sqrt(Math.Min(1, rates[i] / top)));
            var g = new StreamGeometry();
            using (var c = g.Open())
            {
                c.BeginFigure(new Point(p[0].X, h + 2), true, true);
                c.LineTo(p[0], false, false);
                for (int i = 0; i + 1 < p.Length; i++)
                {
                    double mid = (p[i].X + p[i + 1].X) / 2;
                    c.BezierTo(new Point(mid, p[i].Y), new Point(mid, p[i + 1].Y), p[i + 1], false, true);
                }
                c.LineTo(new Point(Math.Max(w, p[p.Length - 1].X), p[p.Length - 1].Y), false, false);
                c.LineTo(new Point(Math.Max(w, p[p.Length - 1].X), h + 2), false, false);
            }
            d.PushClip(new RectangleGeometry(new Rect(0, 0, w, h)));
            d.DrawGeometry(look["Plate"], null, g);
            d.Pop();
        }
    }
}
