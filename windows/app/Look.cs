using System;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Data;
using System.Windows.Documents;
using System.Windows.Media;
using System.Windows.Media.Animation;
using System.Windows.Shapes;
using Microsoft.Win32;

namespace Maple
{
    enum Phase { Off, Starting, On, Searching }

    /// <summary>
    /// The whole window takes the colour of the connection: paper = off, amber = looking for a path, lake green =
    /// connected. The brushes are shared by everything on the screen, so a change of colour is one animation.
    /// </summary>
    class Look
    {
        // Ground and Deep are the two ends of the background; Sunk lies in a plate; Act and Ink are the one important button.
        static readonly string[] Names = { "Ground", "Deep", "Plate", "Sunk", "Leaf", "Vein", "Live", "Text", "Soft", "Act", "Ink" };
        static readonly string[] Paper = { "#F1F5F5", "#DCE5E6", "#FFFFFF", "#EAEFEF", "#BE4430", "#DB8070", "#FFFFFF", "#14201F", "#52625F", "#0C7C74", "#FFFFFF" };
        static readonly string[] Amber = { "#F9C65C", "#EB9F25", "#4DFFFFFF", "#1C5A3A00", "#C98210", "#E5A83C", "#FFF8E2", "#2B1D03", "#523B09", "#2B1D03", "#FFF1D2" };
        static readonly string[] Lake = { "#108A80", "#064F4B", "#24FFFFFF", "#26002422", "#2BA99D", "#66C6BC", "#FFD98A", "#FFFFFF", "#CDEBE7", "#FFFFFF", "#07564F" };
        static readonly string[] PaperNight = { "#19262A", "#0E1618", "#243439", "#19262A", "#B04430", "#CC7362", "#FFFFFF", "#EAF0F0", "#9FB0B3", "#35B5A8", "#06211E" };
        static readonly string[] AmberNight = { "#46320B", "#1F1603", "#1FFFFFFF", "#33000000", "#9C6E17", "#C5923A", "#FFE3A3", "#FFF1D2", "#D8BE82", "#FFE3A3", "#2B1D03" };
        static readonly string[] LakeNight = { "#0C4540", "#051E1C", "#1AFFFFFF", "#33000000", "#17726A", "#3D9289", "#FFD98A", "#ECF7F5", "#A2CCC6", "#ECF7F5", "#0A2F2C" };

        readonly SolidColorBrush[] brushes = new SolidColorBrush[Names.Length];
        string[] shown;

        public Look(ResourceDictionary resources)
        {
            for (int i = 0; i < Names.Length; i++)
            {
                brushes[i] = new SolidColorBrush();
                Ease(brushes[i], Colors.Transparent, 0); // WPF freezes brushes in resources for good, but not animated ones
                resources[Names[i]] = brushes[i];
            }
        }

        /// <summary>The background of the window, which gets darker towards the bottom.</summary>
        public readonly LinearGradientBrush Back = new LinearGradientBrush { StartPoint = new Point(0, 0), EndPoint = new Point(0, 1), GradientStops = { new GradientStop(Colors.Transparent, 0), new GradientStop(Colors.Transparent, 1) } };

        public SolidColorBrush this[string name] => brushes[Array.IndexOf(Names, name)];

        public void Set(Phase phase)
        {
            bool night = Night;
            var to = phase == Phase.Off ? night ? PaperNight : Paper : phase == Phase.On ? night ? LakeNight : Lake : night ? AmberNight : Amber;
            if (to == shown) return;
            for (int i = 0; i < brushes.Length; i++)
            {
                var color = (Color)ColorConverter.ConvertFromString(to[i]);
                Ease(brushes[i], color, shown == null || !Motion ? 0 : 350);
                if (i < 2) Back.GradientStops[i].BeginAnimation(GradientStop.ColorProperty, new ColorAnimation(color, TimeSpan.FromMilliseconds(shown == null || !Motion ? 0 : 350)) { EasingFunction = new CubicEase() });
            }
            shown = to;
        }

        static void Ease(SolidColorBrush brush, Color to, int ms) =>
            brush.BeginAnimation(SolidColorBrush.ColorProperty, new ColorAnimation(to, TimeSpan.FromMilliseconds(ms)) { EasingFunction = new CubicEase() });

        public static bool Night
        {
            get
            {
                try { return (int)Registry.GetValue(@"HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize", "AppsUseLightTheme", 1) == 0; }
                catch (Exception) { return false; }
            }
        }

        /// <summary>Windows can be told to show no animations.</summary>
        public static bool Motion => SystemParameters.ClientAreaAnimation;

        static readonly FontFamily Own = new FontFamily(new Uri("pack://application:,,,/"), "./fonts/#Vazirmatn"), Windows = new FontFamily("Segoe UI, Microsoft YaHei UI");

        /// <summary>Our own font has no Russian and no Chinese letters.</summary>
        public static FontFamily Font(string language) => language == "ru" || language == "zh" ? Windows : Own;
    }

    /// <summary>The small parts that all pages are made of.</summary>
    static class Ui
    {
        public static TextBlock Say(string text, double size = 15, string weight = "", string color = "Text")
        {
            var t = new TextBlock { Text = text, FontSize = size, TextWrapping = TextWrapping.Wrap };
            t.FontWeight = weight == "black" ? FontWeights.Black : weight == "bold" ? FontWeights.Bold : weight == "medium" ? FontWeights.Medium : FontWeights.Normal;
            if (color != "") t.SetResourceReference(TextBlock.ForegroundProperty, color);
            return t;
        }

        public static T At<T>(this T e, double left = 0, double top = 0, double right = 0, double bottom = 0) where T : FrameworkElement
        {
            e.Margin = new Thickness(left, top, right, bottom);
            return e;
        }

        /// <summary>Drawn with the round lines of the leaf's veins, in a box of 24 x 24.</summary>
        public static FrameworkElement Icon(string name, double size = 20)
        {
            string d;
            switch (name)
            {
                case "settings": d = "M4,7.5 L12,7.5 M18.5,7.5 L20,7.5 M4,16.5 L5.5,16.5 M12,16.5 L20,16.5 M15.2,4.7 A2.8,2.8 0 1 1 15.19,4.7 Z M8.8,13.7 A2.8,2.8 0 1 1 8.79,13.7 Z"; break;
                case "back": d = "M19,12 L5,12 M11,6 L5,12 L11,18"; break;
                case "open": d = "M9.5,6 L15.5,12 L9.5,18"; break;
                case "power": d = "M12,3.5 L12,11.5 M7.4,6.4 A8,8 0 1 0 16.6,6.4"; break;
                case "paths": d = "M12,20.5 L12,4 M12,17 Q8,14 4.5,8 M12,17 Q16,14 19.5,8"; break;
                case "report": d = "M5.5,20.5 L5.5,4 L18.5,4 L15.5,8.5 L18.5,13 L5.5,13"; break;
                case "paste": d = "M9,3.8 L15,3.8 L15,7 L9,7 Z M9,5.4 L6,5.4 L6,20.2 L18,20.2 L18,5.4 L15,5.4"; break;
                case "scan": d = "M4.5,4.5 L9.5,4.5 L9.5,9.5 L4.5,9.5 Z M14.5,4.5 L19.5,4.5 L19.5,9.5 L14.5,9.5 Z M4.5,14.5 L9.5,14.5 L9.5,19.5 L4.5,19.5 Z M14.5,14.5 L14.5,16.5 M19.5,14.5 L19.5,19.5 L16.5,19.5"; break;
                case "picture": d = "M6,4.5 L18,4.5 Q20,4.5 20,6.5 L20,17.5 Q20,19.5 18,19.5 L6,19.5 Q4,19.5 4,17.5 L4,6.5 Q4,4.5 6,4.5 Z M4.5,16.5 L9,11.5 L12.5,15 L15,12.5 L19.5,17 M15.5,8.5 L15.6,8.5"; break;
                case "corners": d = "M2,6 L2,3.4 Q2,2 3.4,2 L6,2 M18,2 L20.6,2 Q22,2 22,3.4 L22,6 M22,18 L22,20.6 Q22,22 20.6,22 L18,22 M6,22 L3.4,22 Q2,22 2,20.6 L2,18"; break;
                case "message": d = "M7,4.5 L17,4.5 Q20,4.5 20,7.5 L20,13 Q20,16 17,16 L12,16 L8,19.8 L8,16 L7,16 Q4,16 4,13 L4,7.5 Q4,4.5 7,4.5 Z M8.5,10.3 L15.5,10.3"; break;
                case "plane": d = "M20,4.5 L3.8,11.2 L9.5,13.8 L12.5,19.8 Z M20,4.5 L9.5,13.8"; break;
                case "add": d = "M12,5 L12,19 M5,12 L19,12"; break;
                case "remove": d = "M5,7 L19,7 M9.5,7 L9.5,4.5 L14.5,4.5 L14.5,7 M7,7 L7.8,19.5 L16.2,19.5 L17,7"; break;
                case "minimize": d = "M6,12 L18,12"; break;
                default: d = "M7,7 L17,17 M17,7 L7,17"; break; // close
            }
            var path = new Path { Data = Geometry.Parse(d), StrokeThickness = name == "corners" ? .45 : 2, StrokeStartLineCap = PenLineCap.Round, StrokeEndLineCap = PenLineCap.Round, StrokeLineJoin = PenLineJoin.Round };
            path.SetBinding(Shape.StrokeProperty, new Binding { Path = new PropertyPath(TextElement.ForegroundProperty), RelativeSource = RelativeSource.Self });
            var box = new Canvas { Width = 24, Height = 24 };
            box.Children.Add(path);
            return new Viewbox { Width = size, Height = size, Child = box, VerticalAlignment = VerticalAlignment.Center };
        }

        public static Button Button(FrameworkElement owner, string text, Action click, string style = "PlateButton", string icon = null)
        {
            var row = new StackPanel { Orientation = Orientation.Horizontal };
            if (icon != null) row.Children.Add(Icon(icon));
            if (text != null) row.Children.Add(Say(text, 15, "medium", "").At(icon == null ? 0 : 10));
            var b = new Button { Content = row, Style = (Style)owner.FindResource(style) };
            b.Click += (s, e) => click();
            if (text != null) AutomationProperties.SetName(b, text);
            return b;
        }

        /// <summary>Two buttons side by side, the second one <paramref name="wide"/> times as wide as the first.</summary>
        public static Grid Pair(FrameworkElement first, FrameworkElement second, double wide)
        {
            var row = new Grid();
            foreach (var width in new[] { new GridLength(1, GridUnitType.Star), new GridLength(12), new GridLength(wide, GridUnitType.Star) })
                row.ColumnDefinitions.Add(new ColumnDefinition { Width = width });
            Grid.SetColumn(second, 2);
            row.Children.Add(first);
            row.Children.Add(second);
            return row;
        }

        /// <summary>A few choices side by side, one of them chosen.</summary>
        public static FrameworkElement Choice(FrameworkElement owner, (string key, string text)[] options, string chosen, Action<string> choose)
        {
            var row = new System.Windows.Controls.Primitives.UniformGrid { Columns = options.Length > 4 ? 3 : options.Length, Margin = new Thickness(4) };
            string group = Guid.NewGuid().ToString();
            foreach (var (key, text) in options)
            {
                var r = new RadioButton { GroupName = group, IsChecked = key == chosen, Style = (Style)owner.FindResource("Choice"), Content = Say(text, 15, "medium", "") };
                AutomationProperties.SetName(r, text);
                r.Checked += (s, e) => choose(key);
                row.Children.Add(r);
            }
            var plate = new Border { Child = row, CornerRadius = new CornerRadius(18) };
            plate.SetResourceReference(Border.BackgroundProperty, "Sunk");
            return plate;
        }

        /// <summary>Things that belong together, on a plate of their own.</summary>
        public static Border Card(params UIElement[] parts)
        {
            var list = new StackPanel();
            foreach (var part in parts) if (part != null) list.Children.Add(part);
            var card = new Border { Child = list, CornerRadius = new CornerRadius(22), Padding = new Thickness(18, 9, 18, 9), Margin = new Thickness(0, 0, 0, 12) };
            card.SetResourceReference(Border.BackgroundProperty, "Plate");
            return card;
        }

        /// <summary>A way to another page: an icon with a word below it.</summary>
        public static Button Door(FrameworkElement owner, string text, string icon, Action click)
        {
            var name = Say(text, 12.5, "medium", "").At(0, 5, 0, 0);
            (name.TextAlignment, name.HorizontalAlignment, name.LineHeight) = (TextAlignment.Center, HorizontalAlignment.Center, 16);
            var column = new StackPanel();
            column.Children.Add(Icon(icon, 22));
            column.Children.Add(name);
            var b = new Button { Content = column, Style = (Style)owner.FindResource("LinkButton"), Padding = new Thickness(6, 10, 6, 9), VerticalContentAlignment = VerticalAlignment.Top };
            AutomationProperties.SetName(b, text);
            b.Click += (s, e) => click();
            return b;
        }

        /// <summary>One line of a list from which one is chosen, with room for something at its end.</summary>
        public static RadioButton Pick(FrameworkElement owner, string name, FrameworkElement text, FrameworkElement end, Action choose)
        {
            var row = new DockPanel();
            if (end != null) { DockPanel.SetDock(end, Dock.Right); row.Children.Add(end); }
            row.Children.Add(text);
            var r = new RadioButton { Style = (Style)owner.FindResource("Pick"), Content = row, HorizontalContentAlignment = HorizontalAlignment.Stretch };
            AutomationProperties.SetName(r, name);
            r.Checked += (s, e) => { if (!marking) choose(); }; // not Click: screen readers choose without one
            return r;
        }

        static bool marking;

        /// <summary>Shows a line as chosen, without choosing it.</summary>
        public static void Mark(RadioButton r, bool chosen)
        {
            marking = true;
            r.IsChecked = chosen;
            marking = false;
        }

        /// <summary>Title with an explanation below it.</summary>
        public static StackPanel Lines(string title, string hint)
        {
            var s = new StackPanel { VerticalAlignment = VerticalAlignment.Center };
            s.Children.Add(Say(title, 15, "medium"));
            if (hint != null) s.Children.Add(Say(hint, 12.5, "", "Soft"));
            return s;
        }

        public static CheckBox Switch(FrameworkElement owner, string title, string hint, bool on, Action<bool> change)
        {
            var c = new CheckBox { IsChecked = on, Style = (Style)owner.FindResource("Switch"), Content = Lines(title, hint) }.At(0, 9, 0, 9);
            AutomationProperties.SetName(c, title);
            c.Click += (s, e) => change(c.IsChecked == true);
            return c;
        }

        /// <summary>A line of the settings; it can be clicked when there is something to do.</summary>
        public static FrameworkElement Line(FrameworkElement owner, string title, FrameworkElement hint, bool arrow, Action click)
        {
            var row = new DockPanel { Margin = new Thickness(0, 9, 0, 9) };
            if (arrow)
            {
                var icon = Icon("open");
                DockPanel.SetDock(icon, Dock.Right);
                row.Children.Add(icon);
            }
            var text = Lines(title, null);
            if (hint != null) text.Children.Add(hint);
            row.Children.Add(text);
            if (click == null) return row;
            var b = new Button { Content = row, Style = (Style)owner.FindResource("LineButton") };
            AutomationProperties.SetName(b, title);
            b.Click += (s, e) => click();
            return b;
        }
    }
}
