import { Navbar } from "./components/Navbar";
import { Hero } from "./components/Hero";
import { Features } from "./components/Features";
import { CodePreview } from "./components/CodePreview";
import { OpenSource } from "./components/OpenSource";
import { Footer } from "./components/Footer";

export function App() {
  return (
    <div className="min-h-screen bg-canvas text-cream">
      <Navbar />
      <main>
        <Hero />
        <Features />
        <CodePreview />
        <OpenSource />
      </main>
      <Footer />
    </div>
  );
}

export default App;
